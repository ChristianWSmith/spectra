#!/usr/bin/env node
// test-select.mjs — automatic test selection behind `make test-auto-fast`,
// `make test-auto` and `make test-select` (AGENTS.md, "Automatic test
// selection"). Stdlib only; never edits anything.
//
//   node frontend/scripts/test-select.mjs [--profile fast|normal] [--run] [--json]
//                                         [--base <ref>] [--repo <dir>] [--verbose]
//   node frontend/scripts/test-select.mjs --audit <n> [--repo <dir>]
//
// The default mode is a PLAN: it prints what would run and why, and runs
// nothing. --run executes the plan (vet + lint + the selected tests) — and
// nothing at all when the change set is empty: "no changes" is information,
// not missing information, so a clean tree runs no gate and no test. Only the vet/lint
// gate stays unlocked (measured cheap); only the Go runs that load the machine take the
// heavy lock (scripts/heavy-test, see goLockDecision). The frontend tests and DOM
// harnesses run unlocked.
//
// The two profiles differ in one place only, how much evidence an exclusion
// needs:
//
//   fast    — prune on positive evidence. Go runs the reverse dependency
//             closure of the changed packages as WHOLE packages (dependents
//             are never skipped, and there is no -run name filtering);
//             frontend tests run when an edge reaches them (import graph,
//             textual reference, stem pairing). A test with no edge found is
//             EXCLUDED, never called irrelevant — the plan says so.
//   normal  — the same edges plus everything the graph cannot see: tests that
//             read the filesystem and tests with unresolvable or dynamic
//             imports always run, co-located tests run, and a selection that
//             reaches most of the suite becomes the suite. Go runs ./... and
//             lets the native test cache do the impact analysis (content-keyed
//             and file-read aware, so it beats any graph we could build).
//
// Nothing is persisted: both graphs are rebuilt per run (~0.4 s combined), so
// there is no metadata to go stale. Every fallback only ever BROADENS.
import fs from 'node:fs'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { walk, readText, depsIn } from './modgraph.mjs'

const HERE = path.dirname(fileURLToPath(import.meta.url))
// scripts -> frontend -> src -> repo root; --repo overrides it for audits.
const DEFAULT_REPO = path.resolve(HERE, '../../..')
const FE_PREFIX = 'src/frontend/'
const FULL_HINT = 'make test-full runs the complete suite (tests + vet + lint + deadscans + build)'
const REQUIRE_BASE_MSG = 'test-auto-fast/test-auto need an explicit base: pass BASE=<ref> (the last integrated commit on the target branch)'

// A selection this close to the suite costs the same and explains worse.
const BROADEN_RATIO = 0.8
// Textual-reference floors: below these a token matches prose, not a path.
const MIN_BASENAME = 6
const MIN_PATH_FRAGMENT = 8

// ---------------------------------------------------------------- helpers --

function sh(cmd, args, opts = {}) {
  const r = spawnSync(cmd, args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024, ...opts })
  return { status: r.status ?? 1, out: r.stdout ?? '', err: r.stderr ?? '' }
}

const git = (repo, args) => sh('git', ['-C', repo, ...args])

// The machine-wide heavy lock (scripts/heavy-test) guards only the Go runs that
// load the machine (goLockDecision). The vet/lint gate, frontend node tests, DOM
// harnesses and builds run unlocked. heavy-test passes straight through when the
// caller already holds the lock (SPECTRA_HEAVY_HELD), so a wrapped `make test-auto-fast`
// does not deadlock on its own inner steps. Windows has no flock: run unlocked there.
// The warning-gated frontend build (npm run build: gen-builtin-sources, then
// no-warnings over `vite build`, the same gate `make build` puts on the Svelte
// compile). It runs whenever the change set touches src/frontend, and it does not
// take the heavy lock. The Go bindings it imports are generated (untracked), so
// they are regenerated first: a stale set fails the build on a missing export.
const FE_BUILD = { cmd: process.platform === 'win32' ? 'npm.cmd' : 'npm', args: ['run', 'build'] }
const touchesFrontend = (plan) => plan.changed.some((c) => c.path.startsWith('src/frontend/'))

function heavy(repo, cmd, args, opts) {
  if (process.platform === 'win32') return sh(cmd, args, opts)
  return sh('bash', [path.join(repo, 'scripts', 'heavy-test'), cmd, ...args], opts)
}

// Settings the Makefile passes through the environment (WINE=1, scripts/make/wine.mk):
// SPECTRA_GO_TEST_EXEC is the -exec program of the go test runs (wine), and
// SPECTRA_MAKE_ARGS are extra make words for the vet/lint gate (WINE=1).
const GO_TEST_EXEC = process.env.SPECTRA_GO_TEST_EXEC ? ['-exec', process.env.SPECTRA_GO_TEST_EXEC] : []
const MAKE_ARGS = (process.env.SPECTRA_MAKE_ARGS || '').split(/\s+/).filter(Boolean)
const posix = (p) => p.split(path.sep).join('/')

// ------------------------------------------------------------- change set --

// The baseline is the merge point with main unless the caller names one: a
// branch (or its worktree) plus its working tree is what a developer means by
// "my changes". If no baseline can be established at all, that is missing
// information — the caller turns it into a full run, never into "no changes".
function resolveBase(repo, explicit) {
  if (explicit) return { base: explicit, ok: true }
  for (const candidate of ['main', 'origin/main']) {
    const r = git(repo, ['merge-base', 'HEAD', candidate])
    if (r.status === 0 && r.out.trim()) return { base: r.out.trim(), ok: true }
  }
  return { base: null, ok: false }
}

function changeSet(repo, base) {
  if (!base) return null
  const diff = git(repo, ['diff', '--name-status', '-z', base])
  if (diff.status !== 0) return null
  const status = git(repo, ['status', '--porcelain', '-z'])
  if (status.status !== 0) return null

  const out = new Map()
  const add = (st, p) => out.set(p, { path: p, status: st })

  const tok = diff.out.split('\0').filter((t) => t !== '')
  for (let i = 0; i < tok.length; i++) {
    const st = tok[i]
    if (!/^[ACDMRTUXB]\d*$/.test(st)) return null // never run out of sync
    const p = tok[++i]
    if (p === undefined) return null
    add(st[0], p)
    if (st[0] === 'R' || st[0] === 'C') {
      const old = tok[++i]
      if (old === undefined) return null
      add('D', old)
    }
  }
  for (const entry of status.out.split('\0')) {
    if (!entry) continue
    if (entry.slice(0, 2) === '??') {
      const p = entry.slice(3)
      if (p && !out.has(p)) add('?', p) // untracked, never gitignored
    }
  }
  return [...out.values()].sort((a, b) => a.path.localeCompare(b.path))
}

// ---------------------------------------------------------- classification --
// Generic shapes only: source, test, manifest, unmapped. Unmapped is never
// read as "irrelevant" — it broadens to the full suite.

function isFeTest(rel) {
  if (rel.startsWith(`${FE_PREFIX}src/`)) return /\.test\.js$/.test(rel)
  if (rel.startsWith(`${FE_PREFIX}scripts/`)) return /^src\/frontend\/scripts\/[^/]+\.test\.mjs$/.test(rel)
  if (rel.startsWith(`${FE_PREFIX}test/`)) return /^src\/frontend\/test\/[^/]+\.dom\.mjs$/.test(rel)
  return false
}

// A non-Go file is never a reason to run the Go suite. Its Go tests are the ones
// that embed it (go list's EmbedFiles) or whose source names it (see readMarkers).
function classify(rel) {
  if (rel.startsWith(FE_PREFIX)) {
    if (isFeTest(rel)) return { cls: 'fe-test', language: 'fe' }
    if (rel.startsWith(`${FE_PREFIX}src/`)) return { cls: 'fe-source', language: 'fe' }
    return { cls: 'fe-other', language: 'fe' } // scripts, test helpers, public/, configs
  }
  if (rel.startsWith('src/')) {
    if (rel.endsWith('_test.go')) return { cls: 'go-test', language: 'go' }
    if (rel.endsWith('.go')) return { cls: 'go-source', language: 'go' }
    if (rel === 'src/go.mod' || rel === 'src/go.sum') return { cls: 'go-manifest', language: 'go' }
    return { cls: 'go-data', language: null } // schema.sql, templates, testdata, build/ config
  }
  return { cls: 'other', language: null } // docs, Makefile, golden demos, CI, roadmap
}

// The changes that need the whole Go suite: a module manifest (dependency
// versions move every package). Nothing else forces it.
const forcesFullGo = (c) => c.cls === 'go-manifest'

// ------------------------------------------------------------------- Go ----

// Parse `go list -json -test ./...`: every package variant with its
// transitive dependencies, the package each test variant tests, and which
// packages carry tests at all.
function parseGoList(json) {
  const objs = []
  let depth = 0
  let start = -1
  for (let i = 0; i < json.length; i++) {
    const c = json[i]
    if (c === '{') {
      if (depth === 0) start = i
      depth++
    } else if (c === '}') {
      depth--
      if (depth === 0) {
        try {
          objs.push(JSON.parse(json.slice(start, i + 1)))
        } catch {
          return null
        }
      }
    }
  }
  const pkgByDir = new Map()
  const reverse = new Map() // dependency -> test packages that depend on it
  const testPkgs = new Set()
  const depCount = new Map() // package -> transitive dependency count (weight proxy)
  const embedOwner = new Map() // absolute //go:embed file -> package that embeds it
  for (const o of objs) {
    // The generated test main (`<pkg>.test`) shares the package's directory; it is
    // not a package of its own.
    if (o.ImportPath.endsWith('.test')) continue
    const carries = Boolean(o.ForTest) || (o.TestGoFiles?.length ?? 0) + (o.XTestGoFiles?.length ?? 0) > 0
    if (!o.ForTest && o.Dir) pkgByDir.set(o.Dir, o.ImportPath)
    const owner = o.ForTest || o.ImportPath
    for (const f of [...(o.EmbedFiles || []), ...(o.TestEmbedFiles || []), ...(o.XTestEmbedFiles || [])]) {
      if (o.Dir) embedOwner.set(path.join(o.Dir, f), owner)
    }
    depCount.set(owner, Math.max(depCount.get(owner) ?? 0, (o.Deps || []).length))
    if (!carries) continue
    const target = owner
    if (o.TestGoFiles?.length || o.XTestGoFiles?.length) testPkgs.add(target)
    const deps = new Set(o.Deps || [])
    if (o.ForTest) deps.add(o.ForTest)
    for (const d of deps) {
      if (!reverse.has(d)) reverse.set(d, new Set())
      reverse.get(d).add(target)
    }
  }
  return { pkgByDir, reverse, testPkgs, depCount, embedOwner }
}

// Weight, measured (warm build cache, `go test -short -run '^$'`, peak RSS of the
// test build): annotation 154 deps -> 108 MiB, models 96 MiB, metrics 233 deps ->
// 253 MiB, extract 353 deps -> 343 MiB, store 364 deps -> 373 MiB. The dependency
// count is the structural proxy the graph has without building; the line sits between
// the light and the heavy measurements. Demo-reading runs cost more than the build,
// so a package at or above the line takes the lock even when it is the only one.
const HEAVY_DEPS = 200
// A Go run of this many packages is "several heavy packages" and takes the lock too.
const LOCK_PACKAGES = 3

// The lock guards what loads the machine: the full suite (./...), and a run of
// several packages or of a heavy one. A small targeted run does not take it.
function goLockDecision(packages, info) {
  if (packages.length >= LOCK_PACKAGES) return { locked: true, lockReason: `${packages.length} packages` }
  const heavy = packages.filter((p) => (info.depCount.get(p) ?? 0) >= HEAVY_DEPS)
  if (heavy.length > 0) return { locked: true, lockReason: `heavy: ${heavy.join(' ')}` }
  return { locked: false, lockReason: 'light' }
}

function goInfo(src) {
  // `go list` loads package main, whose //go:embed needs frontend/dist. Same
  // stub `make test`/`vet`/`lint` create on a fresh clone (the Makefile's
  // `frontend/dist:` rule), so a plan works before the first build too.
  if (!fs.existsSync(path.join(src, 'frontend/dist'))) sh('make', ['frontend/dist'], { cwd: src })
  const r = sh('go', ['list', '-json', '-test', './...'], { cwd: src })
  if (r.status !== 0) return null
  const info = parseGoList(r.out)
  if (info) info.readers = goReaders(src, info.pkgByDir)
  return info
}

// A line comment reads nothing: a comment that names AGENTS.md is not a reader.
// The `//` must start a line or follow whitespace, so `"http://x"` stays code.
export function codeOnly(text) {
  return text.replace(/(^|\s)\/\/.*$/gm, '$1')
}

// Every Go source file under src/ (tests included), with its package: the text a
// non-Go change can be named in. A package that names a file reads it.
function goReaders(src, pkgByDir) {
  const out = []
  const visit = (dir) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      const abs = path.join(dir, e.name)
      if (e.isDirectory()) {
        if (abs !== path.join(src, 'frontend') && !e.name.startsWith('.')) visit(abs)
      } else if (e.name.endsWith('.go')) {
        const pkg = packageOf(abs, pkgByDir)
        if (pkg) out.push({ pkg, text: codeOnly(fs.readFileSync(abs, 'utf8')) })
      }
    }
  }
  visit(src)
  return out
}

// How a Go source names a file, as written in the source: its basename, any
// path tail of two or more segments, and any directory tail as a glob (`golden/*`,
// a test that reads every file of the directory). The same rule the
// frontend edges use, without the bare stem (`AGENTS.` matches prose).
function readMarkers(rel) {
  const segs = rel.split('/')
  const base = segs[segs.length - 1]
  const out = new Set()
  if (base.includes('.') && base.length >= MIN_BASENAME) out.add(base)
  for (let i = 0; i < segs.length - 1; i++) {
    const tail = segs.slice(i).join('/')
    if (tail.length >= MIN_PATH_FRAGMENT) out.add(tail)
    const dir = segs.slice(i, segs.length - 1).join('/')
    if (dir.length >= MIN_BASENAME) out.add(`${dir}/*`) // a glob over the directory
  }
  return [...out]
}

// The Go packages whose source names this non-Go file. Tests and non-test
// source both count: a source that opens the file reads it too.
function readersOf(rel, info) {
  const markers = readMarkers(rel)
  const pkgs = new Set()
  for (const r of info.readers) {
    if (!pkgs.has(r.pkg) && markers.some((m) => r.text.includes(m))) pkgs.add(r.pkg)
  }
  return pkgs
}

// The package a changed file belongs to: the nearest ancestor directory that
// is a package. Directory matching rather than GoFiles membership, so a
// platform-tagged file still maps to its package on any GOOS.
function packageOf(absFile, pkgByDir) {
  let dir = path.dirname(absFile)
  for (;;) {
    const pkg = pkgByDir.get(dir)
    if (pkg) return pkg
    const parent = path.dirname(dir)
    if (parent === dir) return null
    dir = parent
  }
}

// fast: the reverse dependency closure — the changed packages AND every
// package that consumes them. Dependents are never skipped, and tests are
// never name-filtered inside a package. Anything Go cannot be scoped from
// (docs, config, manifests, a file outside every package) runs the suite.
// normal: always ./... — the native cache already runs exactly the affected
// closure, and it also sees runtime file reads no graph here can.
function goPlan({ profile, changed, repo, info }) {
  if (changed.length === 0) return { mode: 'none', packages: [], reason: 'no-changes' }
  const goCode = changed.some((c) => c.cls === 'go-source' || c.cls === 'go-test')
  if (profile === 'normal' && goCode) return { mode: 'all', packages: [], reason: 'native-test-cache' }
  if (!info) return { mode: 'all', packages: [], reason: 'go-list-unavailable' }
  if (changed.some(forcesFullGo)) return { mode: 'all', packages: [], reason: 'unscoped-change' }

  // Go code: its own package. A non-Go file: the package that embeds it, and the
  // packages whose source names it (these run as themselves, no dependents: the
  // file is read by those tests and nothing else).
  const owners = new Set()
  const readers = new Set()
  for (const c of changed) {
    const abs = path.join(repo, c.path)
    if (c.cls === 'go-source' || c.cls === 'go-test') {
      const pkg = packageOf(abs, info.pkgByDir)
      if (!pkg) return { mode: 'all', packages: [], reason: 'file-outside-any-package' }
      owners.add(pkg)
    } else if (c.cls === 'go-data' || c.cls === 'other' || c.cls.startsWith('fe-')) {
      const embed = info.embedOwner.get(abs)
      if (embed) owners.add(embed)
      for (const p of readersOf(c.path, info)) readers.add(p)
    }
  }

  // Dependents of Go code (and of embedded data, whose behaviour they consume)
  // are never skipped; whole packages, no -run filtering.
  const selected = new Set()
  for (const p of owners) {
    selected.add(p)
    for (const dep of info.reverse.get(p) || []) selected.add(dep)
  }
  for (const p of readers) selected.add(p)
  const packages = [...selected].filter((p) => info.testPkgs.has(p)).sort()
  if (packages.length === 0) {
    if (goCode) return { mode: 'all', packages: [], reason: 'no-dependent-test-package' }
    return { mode: 'none', packages: [], reason: 'no-go-reader' }
  }
  const reason = goCode || owners.size > 0 ? 'changed-package-plus-dependents' : 'non-go-readers'
  return { mode: 'closure', packages, reason, ...goLockDecision(packages, info) }
}

// ------------------------------------------------------------ frontend -----

function feIndex(frontend) {
  const repoRoot = path.resolve(frontend, '../..')
  const files = [
    ...walk(path.join(frontend, 'src')),
    ...walk(path.join(frontend, 'test')),
    ...walk(path.join(frontend, 'scripts')),
  ]
  const text = readText(files)
  const entries = files.filter((f) => isFeTest(posix(path.relative(repoRoot, f))))
  const entrySet = new Set(entries)

  // Reverse import edges over every indexed file (a test importing a test is
  // still an edge), plus each file's dependency verdict.
  const reverse = new Map()
  const deps = new Map()
  for (const f of files) {
    const d = depsIn(text, f)
    deps.set(f, d)
    for (const dep of d.resolved) {
      if (!reverse.has(dep)) reverse.set(dep, new Set())
      reverse.get(dep).add(f)
    }
  }

  // Opaque: we cannot see what it depends on — an unresolved relative import,
  // a computed dynamic import, or an import.meta.glob.
  const opaque = new Set()
  for (const f of entries) {
    const src = text.get(f)
    if (deps.get(f).unresolved.length > 0) opaque.add(f)
    if (/import\(\s*[^'")]/.test(src) || /import\.meta\.glob/.test(src)) opaque.add(f)
  }
  // Reads the filesystem at runtime: its inputs are invisible to the graph.
  const fsReaders = new Set(
    entries.filter((f) => /(?:readFileSync|readdirSync|readFile|createReadStream|existsSync|openSync)\s*\(/.test(text.get(f))),
  )
  return { text, entries, entrySet, reverse, opaque, fsReaders }
}

// Positive evidence that one test is affected by one changed file:
//   1. it imports the file transitively through the module graph,
//   2. its text mentions the file — written as any suffix of its path
//      (`internal/models/weapons.go` matches a test reading
//      '../../../internal/models/weapons.go'), as one of its ancestor
//      directories, or by name. This is the edge that catches runtime file
//      reads, string-built dynamic imports and harness mounts written as
//      source text,
//   3. it is the file's stem-paired test (foo.js <-> foo.test.js).
// All three only ever ADD tests; none of them is evidence about other tests.
function mentionPredicate(absFile, repo, idx) {
  const rel = posix(path.relative(repo, absFile))
  const base = path.basename(absFile)
  const segments = rel.split('/')
  const candidates = [base] // the bare stem (`AGENTS.`) matches prose, so it is not an edge
  for (let i = 0; i < segments.length; i++) {
    const suffix = segments.slice(i).join('/')
    if (suffix.includes('/')) candidates.push(suffix) // path tail, file included
    const dir = segments.slice(0, segments.length - 1 - i).join('/')
    if (dir) candidates.push(dir) // ancestor directory
  }
  const usable = [...new Set(candidates)].filter((c) =>
    c.includes('/') ? c.length >= MIN_PATH_FRAGMENT : c.length >= MIN_BASENAME,
  )
  return (f) => {
    const src = idx.text.get(f)
    if (!src) return false
    return usable.some((c) => src.includes(c))
  }
}

// The nearest ancestor directory of a file that holds test entries directly:
// the tests written beside it. Walks up from the file's own directory.
function coLocated(absFile, idx, repo) {
  const rel = posix(path.relative(repo, absFile))
  let dir = path.posix.dirname(rel)
  while (dir && dir !== '.') {
    const abs = path.join(repo, dir)
    const hits = idx.entries.filter((t) => path.dirname(t) === abs)
    if (hits.length > 0) return { dir, hits }
    const parent = path.posix.dirname(dir)
    if (parent === dir) break
    dir = parent
  }
  return null
}

function fePlan({ profile, changed, repo, frontend }) {
  const idx = feIndex(frontend)
  if (changed.length === 0) return feResult('none', idx, new Map(), 'no-changes', repo)

  const hits = new Map() // entry -> [reason]
  const push = (f, reason) => {
    if (!idx.entrySet.has(f)) return false
    const list = hits.get(f)
    if (!list) {
      hits.set(f, [reason])
      return true
    }
    if (list.includes(reason)) return false
    list.push(reason)
    return true
  }

  // 1. Every edge from EVERY changed file — a Go file a frontend test reads at
  //    runtime is as much an edge as an import.
  const evidenced = new Set()
  for (const c of changed) {
    const abs = path.join(repo, c.path)
    let grew = false
    const mark = (f, reason) => {
      if (push(f, reason)) grew = true
    }
    const mention = mentionPredicate(abs, repo, idx)
    for (const f of idx.reverse.get(abs) || []) {
      mark(f, `imports:${c.path}`)
      const seen = new Set([f])
      const stack = [f]
      while (stack.length) {
        const cur = stack.pop()
        for (const p of idx.reverse.get(cur) || []) {
          if (seen.has(p)) continue
          seen.add(p)
          mark(p, `imports:${c.path}`)
          stack.push(p)
        }
      }
    }
    for (const t of idx.entries) if (mention(t)) mark(t, `mentions:${c.path}`)
    const stem = path.basename(abs).replace(/\.[^.]+$/, '')
    for (const t of idx.entries) if (path.basename(t) === `${stem}.test.js`) mark(t, `stem-pair:${c.path}`)
    if (idx.entrySet.has(abs)) mark(abs, 'changed-test-file')
    if (grew) evidenced.add(abs)
  }

  // 2. normal: everything the graph cannot see always runs, and every changed
  //    frontend file pulls in its co-located tests.
  if (profile === 'normal') {
    for (const f of idx.fsReaders) push(f, 'always-on:reads-files')
    for (const f of idx.opaque) push(f, 'always-on:unresolvable-imports')
    for (const c of changed.filter((x) => x.cls.startsWith('fe-'))) {
      const col = coLocated(path.join(repo, c.path), idx, repo)
      if (col) for (const t of col.hits) push(t, `co-located:${col.dir}`)
    }
  }

  // 3. Ladder for changed frontend files no edge reached: source files fall
  //    back to their co-located tests, tooling/assets go straight to the suite
  //    (nothing else can account for them). Only then, if nothing at all was
  //    selected, does the frontend suite get skipped.
  const feChanged = changed.filter((c) => c.cls.startsWith('fe-'))
  const unaccounted = feChanged.filter((c) => !evidenced.has(path.join(repo, c.path)))
  let broadenToAll = null
  for (const c of unaccounted) {
    if (c.cls === 'fe-source') {
      const col = coLocated(path.join(repo, c.path), idx, repo)
      if (col) for (const t of col.hits) push(t, `co-located:${col.dir}`)
      else broadenToAll = `no-edge:${c.path}`
    } else {
      broadenToAll = `unaccounted:${c.path}`
    }
    if (broadenToAll) break
  }

  const selected = hits
  if (broadenToAll) return feResult('all', idx, selected, broadenToAll, repo)
  if (selected.size === 0) return feResult('skip', idx, selected, 'no-frontend-edge', repo)
  if (selected.size >= BROADEN_RATIO * idx.entries.length) {
    return feResult('all', idx, selected, `selection>=${Math.round(BROADEN_RATIO * 100)}%`, repo)
  }
  return feResult('selected', idx, selected, 'edges', repo)
}

function feResult(mode, idx, selected, reason, repo) {
  const rel = (f) => posix(path.relative(repo, f))
  const unit = [...selected.keys()].filter((f) => /\.test\.(js|mjs)$/.test(f)).sort().map(rel)
  const dom = [...selected.keys()].filter((f) => f.endsWith('.dom.mjs')).sort().map(rel)
  const excluded =
    mode === 'all'
      ? []
      : [...idx.entries].filter((f) => !selected.has(f)).sort().map((f) => ({ file: rel(f), reason: 'no-edge-found' }))
  const reasons = {}
  for (const list of selected.values()) {
    for (const r of Array.isArray(list) ? list : [list]) {
      const key = r.split(':')[0]
      reasons[key] = (reasons[key] || 0) + 1
    }
  }
  return {
    mode,
    reason,
    total: idx.entries.length,
    selected: selected.size,
    unit,
    dom,
    excluded,
    reasons,
    fsReaders: idx.fsReaders.size,
    opaque: idx.opaque.size,
  }
}

// --------------------------------------------------------------- compose ---

function computePlan({ repo = DEFAULT_REPO, profile = 'fast', base, force = false } = {}) {
  const resolved = resolveBase(repo, base)
  const changed = resolved.ok ? changeSet(repo, resolved.base) : null
  if (changed === null) {
    return {
      profile,
      repo,
      base: resolved.base || null,
      changed: [],
      fatal: 'git-unavailable',
      empty: false,
      forced: false,
      go: { mode: 'all', packages: [], reason: 'git-unavailable' },
      frontend: null,
      fallbacks: [{ trigger: 'git-unavailable', effect: 'full-suite' }],
      commands: [],
    }
  }
  const src = path.join(repo, 'src')
  const frontend = path.join(src, 'frontend')
  const classified = changed.map((c) => ({ ...c, ...classify(c.path) }))
  const info = goInfo(src)
  let go = goPlan({ profile, changed: classified, repo, info })
  let fe = fePlan({ profile, changed: classified, repo, frontend })
  if (force) {
    // FORCE=1: the caller asked for everything, including on a clean tree.
    go = { mode: 'all', packages: [], reason: 'forced' }
    fe = { ...fe, mode: 'all', reason: 'forced' }
  }

  const commands = []
  if (go.mode === 'closure') commands.push(`go test -short -timeout 60m ${go.packages.join(' ')}`)
  if (go.mode === 'all') commands.push('go test -short -timeout 60m ./...')
  if (fe.mode === 'selected' || fe.mode === 'all') {
    // Printed the way they run: the frontend commands with cwd src/frontend.
    const rel = (list) => list.map((p) => posix(path.relative(frontend, path.join(repo, p))))
    const unit = fe.mode === 'all' ? '<all unit tests>' : rel(fe.unit).join(' ')
    const dom = fe.mode === 'all' ? '<all DOM harnesses>' : rel(fe.dom).join(' ')
    if (fe.mode === 'all' || fe.unit.length > 0) commands.push(`(cd frontend && node scripts/gen-builtin-sources.mjs && node --test ${unit})`)
    if (fe.mode === 'all' || fe.dom.length > 0) commands.push(`(cd frontend && node scripts/test-dom.mjs ${dom})`)
  }
  if (touchesFrontend({ changed: classified })) commands.push('make bindings', '(cd frontend && npm run build)')

  const fallbacks = []
  if (go.mode === 'all' && go.reason !== 'native-test-cache') fallbacks.push({ trigger: go.reason, effect: 'full-go-suite' })
  if (fe.mode === 'all') fallbacks.push({ trigger: fe.reason, effect: 'full-frontend-suite' })
  if (fe.mode === 'skip') fallbacks.push({ trigger: fe.reason, effect: 'frontend-skipped' })

  return {
    profile,
    repo,
    base: resolved.base,
    changed: classified,
    fatal: null,
    empty: changed.length === 0 && !force,
    forced: force && changed.length === 0,
    go,
    frontend: fe,
    fallbacks,
    commands,
  }
}

// --------------------------------------------------------------- render ----

function renderPlan(plan, { verbose = false } = {}) {
  const L = [`profile: ${plan.profile}   base: ${plan.base ? plan.base.slice(0, 12) : '(unreadable)'}`]
  if (plan.fatal) {
    L.push(`  ! ${plan.fatal} — what changed cannot be established, so the full suite runs.`)
    return L.join('\n')
  }
  if (plan.empty) {
    L.push('  no changes vs the baseline — nothing to run (no gates, no tests).')
    L.push(`  ${FULL_HINT}; BASE=<ref> re-baselines, FORCE=1 runs everything.`)
    return L.join('\n')
  }
  if (plan.forced) {
    L.push('  FORCE=1 — no changes vs the baseline; running everything by request.')
  } else {
    L.push(`  ${plan.changed.length} changed file(s):`)
    for (const c of plan.changed) L.push(`    ${c.status.padEnd(2)} ${c.path}  [${c.cls}]`)
  }

  L.push('')
  if (plan.go.mode === 'none') L.push('go:       nothing')
  else if (plan.go.mode === 'all') L.push(`go:       full suite (./...) — ${plan.go.reason}; locked`)
  else L.push(`go:       ${plan.go.packages.length} package(s) — ${plan.go.reason}; ${plan.go.locked ? `locked (${plan.go.lockReason})` : `unlocked (${plan.go.lockReason})`}`)

  const fe = plan.frontend
  if (!fe) L.push('frontend: (unavailable)')
  else if (fe.mode === 'none') L.push('frontend: nothing')
  else if (fe.mode === 'skip') L.push(`frontend: skipped — ${fe.reason} (no test reaches this change)`)
  else if (fe.mode === 'all') L.push(`frontend: FULL suite — ${fe.reason} (${fe.total} test entries)`)
  else {
    const domPart = fe.dom.length ? `, ${fe.dom.length} DOM harness(es)` : ''
    L.push(`frontend: ${fe.selected}/${fe.total} test file(s) (${fe.unit.length} unit${domPart}) — ${fe.reason}`)
    L.push(`          selected by: ${Object.entries(fe.reasons).map(([k, v]) => `${k}×${v}`).join(', ')}`)
    L.push(`          excluded ${fe.excluded.length} with reason "no-edge-found"`)
    if (verbose) for (const x of fe.excluded) L.push(`            - ${x.file}`)
    if (verbose) for (const u of fe.unit) L.push(`            + ${u}`)
    if (verbose) for (const d of fe.dom) L.push(`            + ${d}`)
  }

  if (plan.fallbacks.length) {
    L.push('')
    L.push('fallbacks (selection broadened):')
    for (const f of plan.fallbacks) L.push(`  ${f.trigger} -> ${f.effect}`)
  }
  if (plan.commands.length) {
    L.push('')
    L.push('runs:')
    for (const c of plan.commands) L.push(`  ${c}`)
    L.push('  make vet lint')
  }
  L.push(`reduced validation by design — ${FULL_HINT}.`)
  return L.join('\n')
}

// ------------------------------------------------------------- execution ---

// repo-relative plan paths -> paths relative to the frontend directory (the
// cwd every frontend command runs with).
const feArg = (p, repo, frontend) => posix(path.relative(frontend, path.join(repo, p)))

function execute(plan, { repo }) {
  const src = path.join(repo, 'src')
  const frontend = path.join(src, 'frontend')

  if (plan.fatal) {
    console.log(`test-select: ${plan.fatal} — running the full suite (no selection possible).`)
    return runFullWithoutSelection(repo)
  }
  console.log(renderPlan(plan))
  if (plan.empty) return 0 // no changes: no gate, no test, by design
  console.log('')

  // Gates first, fail-fast, through the Makefile's own recipes (MAKEFLAGS is
  // cleared so the nested make does not inherit our jobserver). Unlocked: with a
  // warm cache `make lint` is seconds and a few hundred MiB (measured), so it does
  // not queue the machine behind a Go run.
  const gate = sh('make', ['vet', 'lint', ...MAKE_ARGS], { cwd: src, env: { ...process.env, MAKEFLAGS: '' } })
  process.stdout.write(gate.out)
  process.stderr.write(gate.err)
  if (gate.status !== 0) return gate.status

  let status = 0
  const step = (label, cmd, args, opts) => {
    console.log(`\n== ${label}`)
    const r = sh(cmd, args, opts)
    process.stdout.write(r.out)
    process.stderr.write(r.err)
    if (r.status !== 0 && status === 0) status = r.status
    return r
  }

  const go = plan.go
  const goTest = (label, args, locked) => {
    console.log(`\n== ${label}`)
    const goArgs = ['test', '-short', '-timeout', '60m', ...GO_TEST_EXEC, ...args]
    const r = locked ? heavy(repo, 'go', goArgs, { cwd: src }) : sh('go', goArgs, { cwd: src })
    process.stdout.write(r.out)
    process.stderr.write(r.err)
    if (r.status !== 0 && status === 0) status = r.status
  }
  if (go.mode === 'closure') goTest(`go tests (affected packages${go.locked ? ', locked' : ''})`, go.packages, go.locked)
  else if (go.mode === 'all') goTest('go tests (full suite, cache-scoped, locked)', ['./...'], true)

  const fe = plan.frontend
  if (fe && (fe.mode === 'selected' || fe.mode === 'all')) {
    const unit = fe.mode === 'all' ? null : fe.unit.map((p) => feArg(p, repo, frontend))
    const dom = fe.mode === 'all' ? null : fe.dom.map((p) => feArg(p, repo, frontend))
    if (unit === null || unit.length > 0) {
      step('frontend: generate builtin sources', 'node', ['scripts/gen-builtin-sources.mjs'], { cwd: frontend })
      const files = unit === null ? ['src/**/*.test.js', 'scripts/*.test.mjs'] : unit
      step(`frontend unit tests${unit === null ? ' (full)' : ` (${unit.length} files)`}`, 'node', ['--test', ...files], { cwd: frontend })
    }
    if (dom === null || dom.length > 0) {
      const files = dom === null ? [] : dom
      step(`frontend DOM harnesses${dom === null ? ' (full)' : ` (${dom.length} files)`}`, 'node', ['scripts/test-dom.mjs', ...files], { cwd: frontend })
    }
  }
  if (touchesFrontend(plan)) {
    step('bindings', 'make', ['bindings', ...MAKE_ARGS], { cwd: src, env: { ...process.env, MAKEFLAGS: '' } })
    step('frontend build (warning-gated)', FE_BUILD.cmd, FE_BUILD.args, { cwd: frontend })
  }
  console.log(status === 0 ? '\ntest-select: OK (reduced selection — make test-full runs the complete suite)' : '\ntest-select: FAILED')
  return status
}

// Unreadable git state: run everything without a selection. vet, lint, every
// Go test, every frontend test — test-full minus the deadscans and the build,
// which stay test-full's own steps.
function runFullWithoutSelection(repo) {
  const src = path.join(repo, 'src')
  const frontend = path.join(src, 'frontend')
  let status = 0
  const gate = heavy(repo, 'make', ['vet', 'lint', 'test', ...MAKE_ARGS], { cwd: src, env: { ...process.env, MAKEFLAGS: '' } })
  process.stdout.write(gate.out)
  process.stderr.write(gate.err)
  status = status || gate.status
  const gen = sh('node', ['scripts/gen-builtin-sources.mjs'], { cwd: frontend })
  process.stdout.write(gen.out)
  const tests = sh('node', ['--test', 'src/**/*.test.js', 'scripts/*.test.mjs'], { cwd: frontend })
  process.stdout.write(tests.out)
  process.stderr.write(tests.err)
  status = status || tests.status
  const dom = sh('node', ['scripts/test-dom.mjs'], { cwd: frontend })
  process.stdout.write(dom.out)
  process.stderr.write(dom.err)
  status = status || dom.status
  return status
}

// Exported for scripts/test-select.test.mjs; the CLI below is the only
// production entry point.
export {
  classify,
  parseGoList,
  goPlan,
  feIndex,
  fePlan,
  renderPlan,
  isFeTest,
  coLocated,
  baselineFailures, // exported so its verdict can be exercised without a full audit
  DEFAULT_REPO,
}

// ------------------------------------------------------------------ CLI ----

function main(argv) {
  const args = { profile: 'fast', run: false, json: false, base: null, repo: DEFAULT_REPO, verbose: false, audit: null, force: false }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--run') args.run = true
    else if (a === '--json') args.json = true
    else if (a === '--verbose') args.verbose = true
    else if (a === '--force') args.force = true
    else if (a === '--profile') args.profile = argv[++i]
    else if (a === '--base') args.base = argv[++i]
    else if (a === '--repo') args.repo = path.resolve(argv[++i])
    else if (a === '--audit') args.audit = Number(argv[++i])
    else if (a === '--help' || a === '-h') {
      console.log('usage: test-select.mjs [--profile fast|normal] [--run] [--force] [--json] [--base <ref>] [--repo <dir>] [--verbose] [--audit <n>]')
      return 0
    } else {
      console.error(`unknown argument: ${a}`)
      return 2
    }
  }
  if (args.profile !== 'fast' && args.profile !== 'normal') {
    console.error(`unknown profile: ${args.profile} (want fast or normal)`)
    return 2
  }
  if (args.audit !== null) return audit(args)

  if (args.run) {
    // --run gates and tests: it must be told the base explicitly, and a base
    // that is HEAD itself (or an empty change set) is a vacuous pass, refused.
    if (!args.base) {
      console.error(REQUIRE_BASE_MSG)
      return 2
    }
    const head = git(args.repo, ['rev-parse', '--verify', '-q', 'HEAD^{commit}']).out.trim()
    const baseSha = git(args.repo, ['rev-parse', '--verify', '-q', `${args.base}^{commit}`]).out.trim()
    if (baseSha && head && baseSha === head && !args.force) {
      console.error('empty change set: BASE equals HEAD, nothing selected; choose the pre-change base')
      return 1
    }
  }
  const plan = computePlan({ repo: args.repo, profile: args.profile, base: args.base, force: args.force })
  if (args.json) {
    console.log(JSON.stringify(plan, null, 2))
    return 0
  }
  if (!args.run) {
    if (!args.base) console.log('note: no BASE given, so the baseline is the merge point with main (print-only default; the auto targets require BASE=<ref>)')
    console.log(renderPlan(plan, { verbose: args.verbose }))
    return 0
  }
  if (plan.empty) {
    console.error('empty change set: nothing changed vs BASE, nothing selected; choose the pre-change base')
    return 1
  }
  return execute(plan, { repo: args.repo })
}

// ---------------------------------------------------------------- audit ----
// Accuracy check, because a green selected run says nothing about what was
// excluded: for each sampled commit, compute what EACH profile selects for
// its diff, run both selections AND the whole suite in a throwaway worktree at
// that commit, and report every failure a selection missed. Each miss is then
// classified by re-running it at the commit's PARENT:
//   baseline   — it fails there too: the tree was already red before this
//                change, so the selection omitted a pre-existing failure
//   regression — it passes there: this change introduced it and the selection
//                did not run it (the miss that matters)
//   unknown    — it could not be run at the parent
// Exit status: 1 only for a REGRESSION miss; baseline omissions are reported
// but do not fail the audit.

const escapeRe = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') // '/' stays: go test -run splits subtests on it

// The links scripts/new-worktree makes: demos read-only, the dependency tree
// shared, the DOM harness cache left per-checkout.
function linkDeps(repo, dir) {
  if (fs.existsSync(path.join(repo, 'golden')) && !fs.existsSync(path.join(dir, 'golden'))) {
    fs.symlinkSync(path.join(repo, 'golden'), path.join(dir, 'golden'))
  }
  const fe = path.join(dir, 'src/frontend')
  if (fs.existsSync(path.join(repo, 'src/frontend/node_modules')) && !fs.existsSync(path.join(fe, 'node_modules'))) {
    fs.symlinkSync(path.join(repo, 'src/frontend/node_modules'), path.join(fe, 'node_modules'))
  }
}

function audit({ audit: n, repo }) {
  const log = git(repo, ['log', '--format=%H', '-n', String(n), 'HEAD'])
  if (log.status !== 0) {
    console.error('audit: cannot read git history')
    return 2
  }
  const commits = log.out.trim().split('\n').filter(Boolean)
  const rows = []
  for (const sha of commits) {
    const short = sha.slice(0, 8)
    const dir = path.join('/tmp/opencode/test-select-audit', short)
    console.log(`\n######## audit ${short} ########`)
    sh('rm', ['-rf', dir])
    const add = git(repo, ['worktree', 'add', '--quiet', '--detach', dir, sha])
    if (add.status !== 0) {
      console.error(add.err)
      rows.push({ sha: short, error: 'worktree-add-failed' })
      continue
    }
    try {
      linkDeps(repo, dir)
      const parent = git(dir, ['rev-parse', 'HEAD^']).out.trim()
      const plans = {
        fast: computePlan({ repo: dir, profile: 'fast', base: parent }),
        normal: computePlan({ repo: dir, profile: 'normal', base: parent }),
      }
      for (const name of ['fast', 'normal']) {
        console.log(`--- profile ${name}`)
        console.log(renderPlan(plans[name]))
      }
      const everything = runSelection(dir, fullPlanFor(dir, parent))
      const runs = { fast: runSelection(dir, plans.fast), normal: runSelection(dir, plans.normal) }
      const misses = {}
      for (const name of ['fast', 'normal']) {
        misses[name] = [...everything.failures].filter((f) => !runs[name].failures.has(f)).sort()
      }
      const union = [...new Set([...misses.fast, ...misses.normal])].sort()
      // A baseline check that itself fails must not take the audit down with
      // it: those misses are then reported as 'unknown', never as clean.
      let kinds = new Map(union.map((m) => [m, 'unknown']))
      try {
        kinds = baselineFailures(repo, parent, union)
      } catch (err) {
        console.error(`   baseline check failed: ${err?.message ?? err}`)
      }
      const row = {
        sha: short,
        subject: git(dir, ['log', '--format=%s', '-1']).out.trim(),
        changed: plans.fast.changed.length,
        fullFailures: [...everything.failures].sort(),
        profiles: Object.fromEntries(
          ['fast', 'normal'].map((name) => [
            name,
            {
              selectedGo: plans[name].go.mode === 'closure' ? `${plans[name].go.packages.length} pkgs` : plans[name].go.mode,
              selectedFe: plans[name].frontend ? `${plans[name].frontend.selected}/${plans[name].frontend.total}` : '-',
              selectedFailures: [...runs[name].failures].sort(),
              misses: misses[name],
            },
          ]),
        ),
        misses: union,
        missKinds: Object.fromEntries(union.map((m) => [m, kinds.get(m) ?? 'unknown'])),
        missDetails: Object.fromEntries(union.map((m) => [m, everything.detail.get(m) ?? ''])),
      }
      rows.push(row)
      const tally = (name) => {
        const base = misses[name].filter((m) => kinds.get(m) === 'baseline').length
        const reg = misses[name].filter((m) => kinds.get(m) === 'regression').length
        return `fe=${row.profiles[name].selectedFe} missed=${misses[name].length} (baseline ${base}, regression ${reg})`
      }
      console.log(
        `\naudit ${short}: full failures=${row.fullFailures.length} | fast ${tally('fast')} | normal ${tally('normal')}`,
      )
      for (const m of union) {
        const by = ['fast', 'normal'].filter((name) => misses[name].includes(m))
        console.log(`   MISSED by ${by.join('+')} [${kinds.get(m) ?? 'unknown'}] ${m} — ${row.missDetails[m] || 'no detail'}`)
      }
    } finally {
      git(repo, ['worktree', 'remove', '--force', dir])
      sh('rm', ['-rf', dir])
    }
  }
  console.log('\n==== audit summary ====')
  for (const r of rows) {
    if (r.error) {
      console.log(`${r.sha}  ERROR ${r.error}`)
      continue
    }
    const t = (name) => {
      const p = r.profiles[name]
      const base = p.misses.filter((m) => r.missKinds[m] === 'baseline').length
      const reg = p.misses.filter((m) => r.missKinds[m] === 'regression').length
      return `${name}: fe=${p.selectedFe} miss=${p.misses.length}(base ${base}/reg ${reg})`
    }
    console.log(`${r.sha}  changed=${r.changed} fullFail=${r.fullFailures.length}  ${t('fast')}  ${t('normal')}  ${r.subject}`)
  }
  const baselineOmissions = rows.filter((r) => r.missKinds && Object.values(r.missKinds).includes('baseline')).length
  const regressionMisses = rows.filter((r) => r.missKinds && Object.values(r.missKinds).includes('regression')).length
  console.log(
    regressionMisses === 0
      ? `audit: no regression missed — ${baselineOmissions} commit(s) with baseline omissions (already failing at the parent)`
      : `audit: ${regressionMisses} commit(s) with a REGRESSION the selection missed, ${baselineOmissions} with baseline omissions`,
  )
  fs.mkdirSync('/tmp/opencode', { recursive: true })
  fs.writeFileSync('/tmp/opencode/test-select-audit.json', JSON.stringify(rows, null, 2))
  console.log('audit report: /tmp/opencode/test-select-audit.json')
  return regressionMisses === 0 ? 0 : 1
}

// Re-run each missed failure at the commit's parent: a failure that is already
// there is a baseline omission, one that appears only at this commit is a
// regression the selection did not run.
function baselineFailures(repo, parentSha, ids) {
  const result = new Map(ids.map((id) => [id, 'unknown']))
  if (ids.length === 0 || !parentSha) return result
  const dir = path.join('/tmp/opencode/test-select-audit', `base-${parentSha.slice(0, 8)}`)
  sh('rm', ['-rf', dir])
  if (git(repo, ['worktree', 'add', '--quiet', '--detach', dir, parentSha]).status !== 0) return result
  try {
    linkDeps(repo, dir)
    const src = path.join(dir, 'src')
    const frontend = path.join(src, 'frontend')
    if (!fs.existsSync(path.join(frontend, 'dist'))) sh('make', ['frontend/dist'], { cwd: src })

    const unitIds = ids.filter((i) => i.startsWith('unit:'))
    if (unitIds.length) {
      // The same reference run the full plan makes: a unit failure that shows
      // up here too was already there before this commit.
      sh('node', ['scripts/gen-builtin-sources.mjs'], { cwd: frontend })
      const r = sh('node', ['--test', '--test-reporter=tap', 'src/**/*.test.js', 'scripts/*.test.mjs'], { cwd: frontend })
      const failing = new Set()
      for (const line of `${r.out}\n${r.err}`.split('\n')) {
        const m = line.match(/^not ok \d+ - (.*)$/)
        if (m) failing.add(`unit:${m[1].trim()}`)
      }
      for (const id of unitIds) result.set(id, failing.has(id) ? 'baseline' : 'regression')
    }

    for (const id of ids.filter((i) => i.startsWith('dom:'))) {
      const r = sh('node', [`test/${id.slice(4)}`], { cwd: frontend, timeout: 300_000 })
      const out = `${r.out}\n${r.err}`
      result.set(id, r.status !== 0 || /^\s*FAIL\b|UNCAUGHT/m.test(out) ? 'baseline' : 'regression')
    }

    for (const id of ids.filter((i) => i.startsWith('go:'))) {
      const rest = id.slice(3)
      const at = rest.indexOf('::')
      const pkg = at < 0 ? rest : rest.slice(0, at)
      const test = at < 0 ? null : rest.slice(at + 2)
      const args = ['test', '-short', '-timeout', '10m', '-json']
      if (test) args.push('-run', `^${test.split('/').map(escapeRe).join('/')}$`)
      args.push(pkg)
      const failing = new Set()
      collectGoFailures(sh('go', args, { cwd: src }).out, failing)
      const packageFails = [...failing].some((f) => f === `go:${pkg}` || f.startsWith(`go:${pkg}::`))
      result.set(id, failing.has(id) || (at < 0 && packageFails) ? 'baseline' : 'regression')
    }
    return result
  } finally {
    git(repo, ['worktree', 'remove', '--force', dir])
    sh('rm', ['-rf', dir])
  }
}

// The reference plan: "everything", for the comparison.
function fullPlanFor(dir, base) {
  const plan = computePlan({ repo: dir, profile: 'normal', base })
  plan.go = { mode: 'all', packages: [], reason: 'audit-reference' }
  plan.frontend = { ...(plan.frontend || {}), mode: 'all', reason: 'audit-reference' }
  plan.empty = false
  return plan
}

// Run one plan, collecting the identity of everything that failed, in a shape
// the comparison can diff: Go package/test ids, frontend test file ids.
function runSelection(dir, plan) {
  const src = path.join(dir, 'src')
  const frontend = path.join(src, 'frontend')
  const failures = new Set()
  const detail = new Map() // failure id -> the line that explains it
  // package main embeds frontend/dist; a fresh worktree has none (same stub
  // `make test` creates).
  if (!fs.existsSync(path.join(frontend, 'dist'))) sh('make', ['frontend/dist'], { cwd: src })

  if (plan.go.mode === 'closure') {
    const r = sh('go', ['test', '-short', '-timeout', '60m', '-json', ...plan.go.packages], { cwd: src })
    collectGoFailures(r.out, failures, detail)
  } else if (plan.go.mode === 'all') {
    const r = sh('go', ['test', '-short', '-timeout', '60m', '-json', './...'], { cwd: src })
    collectGoFailures(r.out, failures, detail)
  }

  const fe = plan.frontend
  if (fe && (fe.mode === 'selected' || fe.mode === 'all')) {
    sh('node', ['scripts/gen-builtin-sources.mjs'], { cwd: frontend })
    const unit = fe.mode === 'all' ? ['src/**/*.test.js', 'scripts/*.test.mjs'] : fe.unit.map((p) => feArg(p, dir, frontend))
    if (unit.length > 0) {
      const r = sh('node', ['--test', '--test-reporter=tap', ...unit], { cwd: frontend })
      for (const line of `${r.out}\n${r.err}`.split('\n')) {
        const m = line.match(/^not ok \d+ - (.*)$/)
        if (m) {
          failures.add(`unit:${m[1].trim()}`)
          detail.set(`unit:${m[1].trim()}`, line.trim().slice(0, 200))
        }
      }
    }
    // Harnesses run directly rather than through scripts/test-dom.mjs: the
    // audit compares against commits where the runner has no subset form yet,
    // and a harness's own verdict (exit status, FAIL/UNCAUGHT lines) is what
    // the runner itself judges on. The names come from a directory listing, so
    // they are re-rooted at test/ before they are handed to node.
    const domAll = fs
      .readdirSync(path.join(frontend, 'test'))
      .filter((f) => f.endsWith('.dom.mjs'))
      .sort()
      .map((f) => `test/${f}`)
    const dom = fe.mode === 'all' ? domAll : fe.dom.map((p) => feArg(p, dir, frontend))
    for (const f of dom) {
      // The same per-harness bound scripts/test-dom.mjs applies (300 s), so a
      // wedged harness cannot wedge the audit with it.
      const r = sh('node', [f], { cwd: frontend, timeout: 300_000 })
      const out = `${r.out}\n${r.err}`
      if (r.status !== 0 || /^\s*FAIL\b|UNCAUGHT/m.test(out)) {
        const id = `dom:${path.basename(f)}`
        failures.add(id)
        detail.set(id, firstLine(out))
      }
    }
  }
  return { failures, detail }
}

// The line that explains a failure, for the audit report.
function firstLine(out) {
  for (const l of out.split('\n')) {
    if (/FAIL|UNCAUGHT|Error|Cannot|exit/.test(l)) return l.trim().slice(0, 200)
  }
  return out.split('\n').filter((l) => l.trim()).slice(-1)[0]?.trim().slice(0, 200) ?? ''
}

function collectGoFailures(out, into, detail) {
  let lastOutput = ''
  for (const line of out.split('\n')) {
    if (!line.startsWith('{')) continue
    try {
      const e = JSON.parse(line)
      if (e.Action === 'output' && e.Output) lastOutput = e.Output.trim()
      if (e.Action !== 'fail') continue
      const id = e.Test ? `go:${e.Package}::${e.Test}` : `go:${e.Package}`
      into.add(id)
      if (detail) detail.set(id, (e.Test ? `${e.Test}: ` : '') + lastOutput.slice(0, 180))
    } catch {
      /* non-JSON noise */
    }
  }
}

const invokedDirectly = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)
if (invokedDirectly) process.exit(main(process.argv.slice(2)))
