// Tests for scripts/test-select.mjs — the automatic test selection behind
// make test-auto-fast / make test-auto / make test-select. The unit under test
// is the PLAN: classification, Go package scoping, and the frontend edge
// rules, each pinned on a fixture tree in a temp directory. Execution and the
// audit path are exercised by `make test-select` / `--audit`, not here.
// Run: node --test scripts/test-select.test.mjs   (from src/frontend)
import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import {
  classify,
  isFeTest,
  parseGoList,
  goPlan,
  feIndex,
  fePlan,
  coLocated,
  renderPlan,
  codeOnly,
} from './test-select.mjs'

// ------------------------------------------------------------ classification

test('classify names the generic shape of a changed file', () => {
  assert.equal(classify('src/internal/store/writer.go').cls, 'go-source')
  assert.equal(classify('src/internal/store/writer_test.go').cls, 'go-test')
  assert.equal(classify('src/go.mod').cls, 'go-manifest')
  assert.equal(classify('src/go.sum').cls, 'go-manifest')
  assert.equal(classify('src/build/config.yml').cls, 'go-data') // inside the Go tree, not a Go file
  assert.equal(classify('src/internal/store/schema.sql').cls, 'go-data')
  assert.equal(classify('src/frontend/src/lib/fmt.js').cls, 'fe-source')
  assert.equal(classify('src/frontend/src/lib/fmt.test.js').cls, 'fe-test')
  assert.equal(classify('src/frontend/test/a.dom.mjs').cls, 'fe-test')
  assert.equal(classify('src/frontend/scripts/deadscan.test.mjs').cls, 'fe-test')
  assert.equal(classify('src/frontend/scripts/deadscan.mjs').cls, 'fe-other')
  assert.equal(classify('src/frontend/public/style.css').cls, 'fe-other')
  assert.equal(classify('AGENTS.md').cls, 'other')
  assert.equal(classify('Makefile').cls, 'other')
  assert.equal(classify('golden/de_cache.dem.zst').cls, 'other')
})

test('isFeTest only claims the entries the frontend suite runs', () => {
  assert.ok(isFeTest('src/frontend/src/lib/fmt.test.js'))
  assert.ok(isFeTest('src/frontend/test/a.dom.mjs'))
  assert.ok(isFeTest('src/frontend/scripts/deadscan.test.mjs'))
  assert.ok(!isFeTest('src/frontend/src/lib/fmt.js'))
  assert.ok(!isFeTest('src/frontend/test/a.harness.svelte'))
  assert.ok(!isFeTest('src/frontend/scripts/test-dom.mjs'))
})

// -------------------------------------------------------------- Go scoping --

const goListFixture = JSON.stringify([
  { ImportPath: 'solo', Dir: '/r/src/solo', TestGoFiles: ['solo_test.go'] },
  { ImportPath: 'big', Dir: '/r/src/big', TestGoFiles: ['big_test.go'], Deps: Array.from({ length: 200 }, (_, i) => `dep${i}`) },
  { ImportPath: 'emb', Dir: '/r/src/emb', TestGoFiles: ['emb_test.go'], EmbedFiles: ['schema.sql'] },
  { ImportPath: 'app', Dir: '/r/src/app', TestGoFiles: ['app_test.go'] },
  { ImportPath: 'leaf', Dir: '/r/src/leaf', TestGoFiles: ['leaf_test.go'] },
  { ImportPath: 'mid', Dir: '/r/src/mid', TestGoFiles: ['mid_test.go'], Deps: ['leaf'] },
  { ImportPath: 'mid [mid.test]', ForTest: 'mid', Deps: ['leaf'] },
  { ImportPath: 'mid_test [mid.test]', ForTest: 'mid', Deps: ['leaf', 'mid'] },
  { ImportPath: 'app [app.test]', ForTest: 'app', Deps: ['leaf', 'mid'] },
  { ImportPath: 'notest', Dir: '/r/src/notest' },
])

test('parseGoList keeps dirs, test packages and the reverse dependency edges', () => {
  const info = parseGoList(goListFixture)
  assert.equal(info.pkgByDir.get('/r/src/leaf'), 'leaf')
  assert.equal(info.pkgByDir.has('/r/src/notest'), true)
  assert.ok(info.testPkgs.has('mid'))
  assert.ok(info.testPkgs.has('app'))
  assert.ok(!info.testPkgs.has('notest'))
  // leaf is depended on by the test variants of mid and app
  assert.deepEqual([...info.reverse.get('leaf')].sort(), ['app', 'mid'])
})

const info = parseGoList(goListFixture)
// What the Go sources say: app opens one frontend view, mid globs the golden
// demos, leaf reads nothing.
info.readers = [
  { pkg: 'app', text: 'os.ReadFile("../../frontend/src/lib/views/Builder.svelte")' },
  { pkg: 'mid', text: 'filepath.Glob("../../../golden/*.dem.zst")' },
  { pkg: 'leaf', text: '// no file is read here' },
]

test('parseGoList records the embedded files and the dependency weight', () => {
  assert.equal(info.embedOwner.get('/r/src/emb/schema.sql'), 'emb')
  assert.equal(info.depCount.get('big'), 200)
  assert.equal(info.depCount.get('solo'), 0)
})

test('fast Go runs the changed package and every dependent as whole packages', () => {
  const changed = [{ path: 'src/leaf/leaf.go', cls: 'go-source' }]
  const plan = goPlan({ profile: 'fast', changed, repo: '/r', info })
  assert.equal(plan.mode, 'closure')
  assert.deepEqual(plan.packages, ['app', 'leaf', 'mid']) // dependents never skipped
})

test('fast Go keeps a leaf change to the packages that carry tests', () => {
  const changed = [{ path: 'src/notest/x.go', cls: 'go-source' }]
  const plan = goPlan({ profile: 'fast', changed, repo: '/r', info })
  // nothing depends on it and it has no tests: no selection is not evidence,
  // so the suite runs
  assert.equal(plan.mode, 'all')
  assert.equal(plan.reason, 'no-dependent-test-package')
})

test('a Go change to one light package with no dependents runs unlocked', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'src/solo/s.go', cls: 'go-source' }], repo: '/r', info })
  assert.deepEqual(plan.packages, ['solo'])
  assert.equal(plan.locked, false)
})

test('a heavy package takes the lock even when it is the only one', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'src/big/b.go', cls: 'go-source' }], repo: '/r', info })
  assert.deepEqual(plan.packages, ['big'])
  assert.equal(plan.locked, true)
  assert.match(plan.lockReason, /heavy: big/)
})

test('several packages take the lock', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'src/leaf/leaf.go', cls: 'go-source' }], repo: '/r', info })
  assert.equal(plan.packages.length, 3)
  assert.equal(plan.locked, true)
})

test('a frontend-only change runs no Go test when no Go source names it', () => {
  const changed = [{ path: 'src/frontend/src/lib/x.svelte', cls: 'fe-source' }]
  const plan = goPlan({ profile: 'fast', changed, repo: '/r', info })
  assert.equal(plan.mode, 'none')
  assert.equal(plan.reason, 'no-go-reader')
})

test('a frontend file that a Go test reads runs that test package only', () => {
  const changed = [{ path: 'src/frontend/src/lib/views/Builder.svelte', cls: 'fe-source' }]
  const plan = goPlan({ profile: 'fast', changed, repo: '/r', info })
  assert.equal(plan.mode, 'closure')
  assert.deepEqual(plan.packages, ['app'])
})

test('a docs-only change runs no Go test unless a Go source names the file', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'AGENTS.md', cls: 'other' }], repo: '/r', info })
  assert.equal(plan.mode, 'none')
  assert.equal(plan.reason, 'no-go-reader')
})

test('a Go comment that names a file does not read it, a string literal does', () => {
  assert.equal(codeOnly('// the rules live in AGENTS.md\n').includes('AGENTS.md'), false)
  assert.equal(codeOnly('x := "AGENTS.md" // note').includes('AGENTS.md'), true)
  assert.equal(codeOnly('u := "http://AGENTS.md"').includes('AGENTS.md'), true)
})

test('a docs file named by a Go source runs that package, not its dependents', () => {
  const plan = goPlan({ profile: 'normal', changed: [{ path: 'AGENTS.md', cls: 'other' }], repo: '/r', info: { ...info, readers: [{ pkg: 'leaf', text: 'AGENTS.md' }] } })
  assert.deepEqual(plan.packages, ['leaf'])
  assert.equal(plan.reason, 'non-go-readers')
})

test('a directory glob in a Go source names the files under it, and a sibling does not match', () => {
  const sibling = goPlan({ profile: 'fast', changed: [{ path: 'golden/x.txt', cls: 'other' }], repo: '/r', info: { ...info, readers: [{ pkg: 'app', text: 'golden/other.json' }] } })
  assert.equal(sibling.mode, 'none')
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'golden/de_new.dem.zst', cls: 'other' }], repo: '/r', info })
  assert.deepEqual(plan.packages, ['mid'])
})

test('embedded data runs the package that embeds it and its dependents', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'src/emb/schema.sql', cls: 'go-data' }], repo: '/r', info })
  assert.deepEqual(plan.packages, ['emb'])
  assert.equal(plan.mode, 'closure')
})

test('non-Go changes never fall back to the full Go suite', () => {
  for (const c of [
    { path: 'AGENTS.md', cls: 'other' },
    { path: 'src/frontend/src/lib/x.svelte', cls: 'fe-source' },
    { path: 'src/testdata/unread.json', cls: 'go-data' },
  ]) {
    assert.notEqual(goPlan({ profile: 'fast', changed: [c], repo: '/r', info }).mode, 'all', c.path)
    assert.notEqual(goPlan({ profile: 'normal', changed: [c], repo: '/r', info }).mode, 'all', c.path)
  }
})

test('normal Go always delegates to the native test cache', () => {
  const changed = [{ path: 'src/leaf/leaf.go', cls: 'go-source' }]
  const plan = goPlan({ profile: 'normal', changed, repo: '/r', info })
  assert.equal(plan.mode, 'all')
  assert.equal(plan.reason, 'native-test-cache')
})

test('a module manifest broadens fast Go to the whole suite', () => {
  const plan = goPlan({ profile: 'fast', changed: [{ path: 'src/go.sum', cls: 'go-manifest' }], repo: '/r', info })
  assert.equal(plan.mode, 'all')
  assert.equal(plan.reason, 'unscoped-change')
})

test('a data file no Go source names selects no Go test', () => {
  const plan = goPlan({
    profile: 'fast',
    changed: [{ path: 'src/internal/store/testdata/x.json', cls: 'go-data' }],
    repo: '/r',
    info,
  })
  assert.equal(plan.mode, 'none')
})

test('an empty change set selects nothing at all', () => {
  assert.equal(goPlan({ profile: 'fast', changed: [], repo: '/r', info }).mode, 'none')
})

// ------------------------------------------------------ frontend selection --

// A miniature frontend: one imported test, one runtime file reader, one
// opaque (computed dynamic import) test, one source nothing reaches, one
// harness, and the tooling that drives the sweep.
function fixtureTree() {
  const repo = fs.mkdtempSync(path.join(os.tmpdir(), 'test-select-fixture-'))
  const fe = path.join(repo, 'src/frontend')
  const write = (rel, body) => {
    fs.mkdirSync(path.dirname(path.join(fe, rel)), { recursive: true })
    fs.writeFileSync(path.join(fe, rel), body)
  }
  write('src/lib/a.js', 'export const a = 1\n')
  write('src/lib/a.test.js', "import { a } from './a.js'\nimport test from 'node:test'\ntest('a', () => {})\n")
  write('src/lib/b.js', 'export const b = 2\n')
  write('src/lib/b.test.js',
    "import test from 'node:test'\nimport { readFileSync } from 'node:fs'\n" +
      "const GO = new URL('../../../internal/x.go', import.meta.url)\n" +
      "test('b', () => readFileSync(GO))\n",
  )
  write('src/lib/c.js', 'export const c = 3\n')
  write(
    'src/lib/c.test.js',
    "import test from 'node:test'\nconst name = 'y'\nconst load = () => import('./' + name)\ntest('c', () => load())\n",
  )
  write('src/lib/d.js', 'export const d = 4\n') // no test reaches it
  write('src/lib/e.js', 'export const e = 5\n')
  write('src/lib/e.test.js', "import { e } from './e.js'\nimport test from 'node:test'\ntest('e', () => {})\n")
  for (const name of ['x', 'y', 'z']) {
    write(`src/other/${name}.js`, `export const ${name} = 6\n`)
    write(`src/other/${name}.test.js`, `import { ${name} } from './${name}.js'\nimport test from 'node:test'\ntest('${name}', () => {})\n`)
  }
  write('test/h.dom.mjs', "import '../src/lib/a.js'\n")
  write('scripts/runner.mjs', '// drives the sweep; nothing imports it\n')
  return { repo, fe }
}

const plan = (changed, profile, repo, fe) =>
  fePlan({ profile, changed: changed.map((p) => ({ path: p, ...classify(p) })), repo, frontend: fe })

test('an import edge selects the test that imports the changed file', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/src/lib/a.js'], 'fast', repo, fe)
  assert.equal(r.mode, 'selected')
  assert.ok(r.unit.includes('src/frontend/src/lib/a.test.js'))
  assert.ok(r.dom.includes('src/frontend/test/h.dom.mjs')) // the harness imports it too
  assert.ok(!r.unit.includes('src/frontend/src/lib/b.test.js'))
})

test('a textual reference selects a test that reads the file at runtime', () => {
  const { repo, fe } = fixtureTree()
  fs.mkdirSync(path.join(repo, 'src/internal'), { recursive: true })
  fs.writeFileSync(path.join(repo, 'src/internal/x.go'), 'package x\n')
  const r = plan(['src/internal/x.go'], 'fast', repo, fe)
  assert.equal(r.mode, 'selected')
  assert.ok(r.unit.includes('src/frontend/src/lib/b.test.js')) // its text names internal/x.go
})

test('fast excludes tests with no edge and says so as "no-edge-found"', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/src/lib/e.js'], 'fast', repo, fe)
  assert.equal(r.mode, 'selected')
  assert.ok(r.excluded.every((x) => x.reason === 'no-edge-found'))
  assert.ok(r.excluded.some((x) => x.file === 'src/frontend/src/lib/a.test.js'))
  assert.ok(!r.excluded.some((x) => x.file === 'src/frontend/src/lib/e.test.js'))
})

test('normal always runs filesystem readers and opaque tests', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/src/lib/e.js'], 'normal', repo, fe)
  assert.equal(r.mode, 'selected')
  assert.ok(r.unit.includes('src/frontend/src/lib/b.test.js'), 'fs reader')
  assert.ok(r.unit.includes('src/frontend/src/lib/c.test.js'), 'computed dynamic import')
})

test('a source file no edge reaches falls back to its co-located tests', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/src/lib/d.js'], 'fast', repo, fe)
  assert.equal(r.mode, 'selected') // lib/ holds tests, so the ladder stops there
  assert.ok(r.unit.length > 0)
  assert.ok(r.unit.every((f) => f.startsWith('src/frontend/src/lib/')))
})

test('tooling nothing accounts for broadens to the full frontend suite', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/scripts/runner.mjs'], 'fast', repo, fe)
  assert.equal(r.mode, 'all')
  assert.match(r.reason, /^unaccounted:/)
  assert.equal(r.excluded.length, 0) // an all-run excludes nothing
})

test('a change outside the frontend with no edge skips the frontend suite', () => {
  const { repo, fe } = fixtureTree()
  fs.writeFileSync(path.join(repo, 'notes.md'), 'docs\n')
  const r = plan(['notes.md'], 'fast', repo, fe)
  assert.equal(r.mode, 'skip')
  assert.equal(r.reason, 'no-frontend-edge')
})

test('a selection that reaches most of the suite becomes the suite', () => {
  const { repo, fe } = fixtureTree()
  const many = ['a.js', 'b.js', 'c.js', 'd.js', 'e.js'].map((f) => `src/frontend/src/lib/${f}`)
  many.push(...['x.js', 'y.js', 'z.js'].map((f) => `src/frontend/src/other/${f}`))
  const r = plan(many, 'normal', repo, fe)
  assert.equal(r.mode, 'all')
  assert.match(r.reason, /selection/)
})

test('an empty change set selects nothing on either profile', () => {
  const { repo, fe } = fixtureTree()
  for (const profile of ['fast', 'normal']) {
    const r = fePlan({ profile, changed: [], repo, frontend: fe })
    assert.equal(r.mode, 'none', profile)
    assert.equal(r.reason, 'no-changes')
  }
})

test('coLocated stops at the nearest directory that holds tests', () => {
  const { repo, fe } = fixtureTree()
  const idx = feIndex(fe)
  const col = coLocated(path.join(fe, 'src/lib/d.js'), idx, repo)
  assert.equal(col.dir, 'src/frontend/src/lib')
  assert.equal(col.hits.length, 4) // a, b, c and e tests live beside d.js
  // tooling has no test beside it and no ancestor with one either
  assert.equal(coLocated(path.join(fe, 'scripts/runner.mjs'), idx, repo), null)
})

// ------------------------------------------------------------------ render --

test('the plan spells an exclusion as "no-edge-found", never "irrelevant"', () => {
  const { repo, fe } = fixtureTree()
  const r = plan(['src/frontend/src/lib/e.js'], 'fast', repo, fe)
  const text = renderPlan({
    profile: 'fast',
    base: 'abcdef1234567890',
    changed: [{ path: 'src/frontend/src/lib/e.js', status: 'M', cls: 'fe-source' }],
    go: { mode: 'closure', packages: ['a', 'b'], reason: 'changed-package-plus-dependents' },
    frontend: r,
    fallbacks: [],
    commands: [],
    empty: false,
    fatal: null,
  })
  assert.match(text, /no-edge-found/)
  assert.ok(!/irrelevant/.test(text))
  assert.match(text, /make test-full runs the complete suite/)
})
