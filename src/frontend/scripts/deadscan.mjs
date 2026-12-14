// Report-only dead-code scan for the frontend. Stdlib-only; never edits.
// Usage: node scripts/deadscan.mjs   (run from src/frontend; `make deadscan` in src/)
//
// Reports (each finding names its section; any finding exits 1):
//   1. modules under src/ not reachable from src/main.js (tests excluded)
//   2. named/default imports used nowhere else in their file
//   3. top-level declarations whose name occurs only once across src/ and test/
//   4. CSS class selectors in public/*.css that no source file, and no JavaScript
//      shipped by an installed dependency (node_modules), mentions. Checked only
//      when the dependency tree is installed and complete; otherwise the classes
//      are reported as unchecked (a note), never as dead.
//   5. keys of module-level object constants never read by key
//   6. routes the router can parse but no shipped source navigates to, with the
//      component that only that route renders (the route's exclusive view)
//
// Every finding is a candidate, not a verdict. The rules here are the only way
// to clear one: there is no exception list, allowlist or name list.
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve(process.cwd())
const srcDir = path.join(root, 'src')
const testDir = path.join(root, 'test')
const publicDir = path.join(root, 'public')

// Findings per section, printed and counted by finding().
const findings = new Map()
function finding(section, line) {
  console.log(line)
  findings.set(section, (findings.get(section) ?? 0) + 1)
}

function walk(dir, out = [], exts = /\.(m?js|svelte|ts)$/) {
  if (!fs.existsSync(dir)) return out
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    if (['node_modules', 'dist', 'bindings'].includes(e.name)) continue
    const p = path.join(dir, e.name)
    if (e.isDirectory()) walk(p, out, exts)
    else if (exts.test(e.name)) out.push(p)
  }
  return out
}

const srcFiles = walk(srcDir)
// Generated builtin sources embed Svelte text as strings; skip them for import analysis.
const isGenerated = (f) => f.includes(`${path.sep}generated${path.sep}`)
const testFiles = walk(testDir)
const isTest = (f) => testFiles.includes(f) || /\.test\.js$/.test(f)
const text = new Map([...srcFiles, ...testFiles].map((f) => [f, fs.readFileSync(f, 'utf8')]))
const rel = (f) => path.relative(root, f)

function resolveSpec(from, spec) {
  if (!spec.startsWith('.')) return null
  const base = path.resolve(path.dirname(from), spec)
  for (const c of [base, `${base}.js`, `${base}.mjs`, `${base}.svelte`, path.join(base, 'index.js')])
    if (text.has(c)) return c
  return null
}

// ---- 1. reachability from the app entry ----
const edges = new Map()
const specRes = [
  /(?:^|[\s;])(?:import|export)\s[^'"`;]*?from\s*['"]([^'"]+)['"]/gm,
  /(?:^|[\s;])import\s*['"]([^'"]+)['"]/gm,
  /import\(\s*['"]([^'"]+)['"]\s*\)/g,
  /new URL\(\s*['"]([^'"]+)['"]/g,
]
for (const f of text.keys()) {
  const deps = []
  for (const re of specRes) {
    let m
    re.lastIndex = 0
    while ((m = re.exec(text.get(f)))) {
      const r = resolveSpec(f, m[1])
      if (r) deps.push(r)
    }
  }
  edges.set(f, deps)
}
const reach = new Set()
const stack = [path.join(srcDir, 'main.js')]
while (stack.length) {
  const f = stack.pop()
  if (reach.has(f)) continue
  reach.add(f)
  for (const d of edges.get(f) ?? []) stack.push(d)
}
console.log('== 1. src modules not reachable from src/main.js')
for (const f of srcFiles) if (!reach.has(f) && !isTest(f) && !isGenerated(f) && !f.endsWith('.d.ts')) finding(1, `  ${rel(f)}`)

// ---- 2. imports used only at the import site ----
// A use is any occurrence of the name not preceded by an identifier char or a
// dot, except that a spread (`...name`) counts as a use.
const useCount = (src, id) => {
  const re = new RegExp(`(?<![\\w$])(?:\\.\\.\\.)?${id.replace(/\$/g, '\\$')}(?![\\w$])`, 'g')
  let n = 0
  for (const m of src.matchAll(re)) {
    const before = src.slice(Math.max(0, m.index - 3), m.index)
    if (before.endsWith('.') && !before.endsWith('...')) continue // obj.name
    n++
  }
  return n
}
console.log('\n== 2. imported names used only at their import')
for (const f of [...srcFiles, ...testFiles]) {
  if (isGenerated(f)) continue
  const src = text.get(f)
  const named = /^import\s*(?:[A-Za-z_$][\w$]*\s*,\s*)?\{([^}]+)\}\s*from\s*['"][^'"]+['"]/gm
  let m
  while ((m = named.exec(src)))
    for (const part of m[1].split(',')) {
      const id = part.replace(/^\s*type\s+/, '').trim().split(/\s+as\s+/).pop()
      if (id && useCount(src, id) <= 1) finding(2, `  ${rel(f)}: ${id}`)
    }
  const def = /^import\s+([A-Za-z_$][\w$]*)\s*(?:,\s*\{[^}]*\})?\s*from\s*['"][^'"]+['"]/gm
  while ((m = def.exec(src))) if (useCount(src, m[1]) <= 1) finding(2, `  ${rel(f)}: default ${m[1]}`)
}

// ---- 3. top-level declarations referenced nowhere else ----
const corpus = [...text.values()].join('\n')
const countWord = (id) => {
  let n = 0
  const re = new RegExp(`(?<![\\w$])${id.replace(/\$/g, '\\$')}(?![\\w$])`, 'g')
  for (const _ of corpus.matchAll(re)) n++
  return n
}
console.log('\n== 3. top-level declarations with a single occurrence across src/ and test/')
const declRe = /^(?:export\s+)?(?:async\s+)?(?:function\*?|const|let|var|class)\s+([A-Za-z_$][\w$]*)/gm
for (const f of srcFiles) {
  if (isTest(f) || isGenerated(f)) continue
  let m
  declRe.lastIndex = 0
  while ((m = declRe.exec(text.get(f)))) {
    if (countWord(m[1]) <= 1) finding(3, `  ${rel(f)}: ${m[1]}`)
  }
}

// ---- 4. CSS classes no source file mentions ----
const sources = [...srcFiles, ...testFiles, path.join(root, 'index.html')].filter((f) => fs.existsSync(f))
const sourceText = sources.map((f) => fs.readFileSync(f, 'utf8')).join('\n')
const cssFiles = walk(publicDir, [], /\.css$/)
// Source files that are not app modules (type declarations) are not reachability roots.
// A class is used when it is mentioned, as a string or an identifier, in a source
// file or in the JavaScript an installed dependency ships. A runtime that adds a
// class (a native drop, say) names it in its package, not in this repo — the
// installed tree, not package.json, is where that lives, so every JavaScript
// file under it counts whether the package is declared or injected.
//
// The dependency tree is the other half of the claim, so the claim is only made
// when that tree is actually there to search: the search runs for the classes the
// sources did not clear, reads one dependency file at a time, and stops as soon as
// every one of them is found. When the installed tree is absent or incomplete
// (dependencies not installed), "no installed dependency mentions it" cannot be
// shown, and the class is reported as unchecked rather than dead — an environment
// to fix, never a verdict on the code.
function* walkDependencyFiles(dir, seenDirs = new Set()) {
  let entries
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true })
  } catch {
    return // missing or unreadable directory (a broken symlink, a permission error)
  }
  for (const e of entries) {
    const p = path.join(dir, e.name)
    if (e.isDirectory()) {
      yield* walkDependencyFiles(p, seenDirs)
    } else if (e.isSymbolicLink()) {
      // A symlinked package (workspace, link farm) is part of the tree too; the
      // visited set keeps a cycle from turning the walk into a loop.
      let st
      try {
        st = fs.statSync(p)
      } catch {
        continue // broken link
      }
      if (st.isDirectory()) {
        let real
        try {
          real = fs.realpathSync(p)
        } catch {
          continue
        }
        if (seenDirs.has(real)) continue
        seenDirs.add(real)
        yield* walkDependencyFiles(p, seenDirs)
      } else if (/\.(m?js|cjs)$/.test(e.name)) yield p
    } else if (/\.(m?js|cjs)$/.test(e.name)) yield p
  }
}
// The installed tree must be present AND complete for the negative to hold: a tree
// missing a package that package.json declares is an install that has not been run,
// not evidence that nothing references the class.
function dependencyTreeGap(depRoot) {
  let entries = null
  try {
    entries = fs.readdirSync(depRoot)
  } catch {
    entries = null // missing or unreadable: dependencies have not been installed
  }
  if (!entries || entries.length === 0) return 'no installed dependencies found'
  const pkgPath = path.join(root, 'package.json')
  if (fs.existsSync(pkgPath)) {
    let pkg = null
    try {
      pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'))
    } catch {
      pkg = null // unreadable package.json: the tree itself is the only declaration there is
    }
    if (pkg) {
      const declared = Object.keys({ ...pkg.dependencies, ...pkg.devDependencies })
      const missing = declared.filter((n) => !fs.existsSync(path.join(depRoot, n)))
      if (missing.length) return `${missing.length} of ${declared.length} declared dependencies are not installed`
    }
  }
  return ''
}
// One mention test per class: the class as a whole token, so `a-b` is not cleared
// by `a-b-c`.
const mentionRe = (cls) => new RegExp(`(?<![\\w-])${cls.replace(/-/g, '\\-')}(?![\\w-])`)

console.log('\n== 4. CSS class selectors no source or installed dependency mentions')
// Pass 1: the classes no source file mentions, in CSS order.
const unclaimed = []
for (const c of cssFiles) {
  // Blank comments and URLs first: `http://www.w3.org` is not a class selector.
  const css = fs.readFileSync(c, 'utf8').replace(/\/\*[\s\S]*?\*\//g, '').replace(/https?:\/\/\S+/g, '')
  const seen = new Set()
  for (const m of css.matchAll(/\.(-?[A-Za-z_][\w-]*)/g)) {
    const cls = m[1]
    if (seen.has(cls)) continue
    seen.add(cls)
    if (!mentionRe(cls).test(sourceText)) unclaimed.push({ cls, file: c })
  }
}
// Pass 2: clear what the installed dependencies mention — one tree walk, per file
// every still-unclaimed class, stopping when nothing is left to prove.
if (unclaimed.length) {
  const depRoot = path.join(root, 'node_modules')
  const gap = dependencyTreeGap(depRoot)
  if (gap) {
    console.error(`note: ${unclaimed.length} class(es) not checked against installed dependencies (${gap}). Install the dependencies and re-run the scan.`)
  } else {
    const res = unclaimed.map((u) => ({ ...u, re: mentionRe(u.cls), cleared: false }))
    let pending = res.length
    for (const f of walkDependencyFiles(depRoot)) {
      const body = fs.readFileSync(f, 'utf8')
      for (const r of res) {
        if (r.cleared) continue
        if (r.re.test(body)) {
          r.cleared = true
          pending--
        }
      }
      if (pending === 0) break // every candidate found in a dependency: stop reading
    }
    for (const r of res) if (!r.cleared) finding(4, `  ${rel(r.file)}: .${r.cls}`)
  }
}

// ---- 5. keys of module-level object constants never read by key ----
// Every finding is a candidate for a hand check. The rules only ever make a
// report narrower: a key is reported when every mention of its object is
// understood and none reads the key. Any mention that is not understood makes
// the whole object silent. Reads are searched in raw text, so a mention in a
// comment counts as a read (a missed dead key, never a false one).
//
// Tokenizing: strings, templates, comments and regex literals are skipped. A
// `/` starts a regex when the token before it is not a value. A `/` in code
// inside an object body (a regex or a division) makes that object unanalysable.
const REGEX_AFTER_KEYWORD = new Set(['await', 'case', 'delete', 'do', 'else', 'in', 'instanceof', 'new', 'of', 'return', 'throw', 'typeof', 'void', 'yield'])
// src is the text before position i; true when a `/` at i starts a regex.
function regexStartsAt(src, i) {
  let k = i - 1
  while (k >= 0 && /\s/.test(src[k])) k--
  if (k < 0) return true
  const c = src[k]
  if (/[\w$]/.test(c)) {
    let s = k
    while (s > 0 && /[\w$]/.test(src[s - 1])) s--
    return REGEX_AFTER_KEYWORD.has(src.slice(s, k + 1))
  }
  return !')]}"\'`'.includes(c)
}
// src[i] is a quote or backtick; returns the index just past the literal.
function skipLiteral(src, i) {
  const q = src[i]
  if (q === '`') return skipTemplate(src, i)
  for (let j = i + 1; j < src.length; j++) {
    if (src[j] === '\\') j++
    else if (src[j] === q) return j + 1
  }
  return src.length
}
function skipTemplate(src, i) {
  for (let j = i + 1; j < src.length; j++) {
    if (src[j] === '\\') j++
    else if (src[j] === '`') return j + 1
    else if (src[j] === '$' && src[j + 1] === '{') j = skipGroup(src, j + 1) - 1
  }
  return src.length
}
// src[i] is a `/` that starts a regex; returns the index just past it and its flags.
function skipRegex(src, i) {
  let inClass = false
  for (let j = i + 1; j < src.length; j++) {
    const c = src[j]
    if (c === '\\') j++
    else if (c === '\n') return j
    else if (inClass) {
      if (c === ']') inClass = false
    } else if (c === '[') inClass = true
    else if (c === '/') {
      j++
      while (j < src.length && /[a-z]/i.test(src[j])) j++
      return j
    }
  }
  return src.length
}
// src[i] is an opener; returns the index just past its matching closer.
function skipGroup(src, i) {
  let depth = 0
  for (let j = i; j < src.length; j++) {
    const c = src[j]
    if (c === '"' || c === "'" || c === '`') j = skipLiteral(src, j) - 1
    else if (c === '/' && regexStartsAt(src, j)) j = skipRegex(src, j) - 1
    else if (c === '{' || c === '(' || c === '[') depth++
    else if (c === '}' || c === ')' || c === ']') {
      depth--
      if (depth === 0) return j + 1
    }
  }
  return src.length
}
// Blanks comments (keeping newlines) so later scans see code only. The regex
// test looks at the output so far, so a comment before a regex is not read as code.
function maskComments(src) {
  let out = ''
  let i = 0
  while (i < src.length) {
    const c = src[i]
    if (c === '"' || c === "'" || c === '`') {
      const end = skipLiteral(src, i)
      out += src.slice(i, end)
      i = end
    } else if (c === '/' && src[i + 1] === '/') {
      const nl = src.indexOf('\n', i)
      const end = nl < 0 ? src.length : nl
      out += ' '.repeat(end - i)
      i = end
    } else if (c === '/' && src[i + 1] === '*') {
      const close = src.indexOf('*/', i + 2)
      const end = close < 0 ? src.length : close + 2
      out += src.slice(i, end).replace(/[^\n]/g, ' ')
      i = end
    } else if (c === '/' && regexStartsAt(out, out.length)) {
      const end = skipRegex(src, i)
      out += src.slice(i, end)
      i = end
    } else {
      out += c
      i++
    }
  }
  return out
}
// Blanks every string, template and regex literal (keeping newlines and length).
function blankLiterals(src) {
  let out = ''
  let i = 0
  while (i < src.length) {
    const c = src[i]
    let end = -1
    if (c === '"' || c === "'" || c === '`') end = skipLiteral(src, i)
    else if (c === '/' && regexStartsAt(src, i)) end = skipRegex(src, i)
    if (end < 0) {
      out += c
      i++
    } else {
      out += src.slice(i, end).replace(/[^\n]/g, ' ')
      i = end
    }
  }
  return out
}
// True when [from, to) holds a `/` in code (outside strings): a regex or a division.
function hasCodeSlash(src, from, to) {
  for (let j = from; j < to; j++) {
    const c = src[j]
    if (c === '"' || c === "'" || c === '`') j = skipLiteral(src, j) - 1
    else if (c === '/') return true
  }
  return false
}
// Top-level comma-separated entries of the object body [from, to).
function topLevelEntries(src, from, to) {
  const entries = []
  let start = from
  for (let j = from; j < to; j++) {
    const c = src[j]
    if (c === '"' || c === "'" || c === '`') j = skipLiteral(src, j) - 1
    else if (c === '{' || c === '(' || c === '[') j = skipGroup(src, j) - 1
    else if (c === ',') {
      entries.push([start, j])
      start = j + 1
    }
  }
  entries.push([start, to])
  return entries
}
// Import and export-list statements of a file, with each specifier's span.
// A specifier list that is not plain names makes the statement opaque.
function parseParts(inner, base) {
  const parts = []
  let pos = 0
  for (const chunk of inner.split(',')) {
    const start = pos
    pos += chunk.length + 1
    const trimmed = chunk.trim()
    if (!trimmed) continue
    const pm = /^(?:type\s+)?([\w$]+)(?:\s+as\s+([\w$]+))?$/.exec(trimmed)
    if (!pm) return null
    const lead = chunk.length - chunk.trimStart().length
    parts.push({
      s: base + start + lead,
      e: base + start + lead + trimmed.length,
      orig: pm[1],
      name: pm[2] ?? pm[1], // local binding for an import, exported name for an export
      aliased: pm[2] !== undefined,
    })
  }
  return parts
}
function statement(m, inner, base, target) {
  const parts = parseParts(inner, base)
  return { s: m.index, e: m.index + m[0].length, target, parts: parts ?? [], opaque: parts === null }
}
function parseStatements(f, src) {
  const out = []
  for (const m of src.matchAll(/\bimport\s*(?:[\w$]+\s*,\s*)?\{([^}]*)\}\s*from\s*['"]([^'"\n]+)['"]/dg))
    out.push(statement(m, m[1], m.indices[1][0], resolveSpec(f, m[2])))
  for (const m of src.matchAll(/\bexport\s*\{([^}]*)\}(?:\s*from\s*['"]([^'"\n]+)['"])?/dg))
    out.push(statement(m, m[1], m.indices[1][0], m[2] === undefined ? f : resolveSpec(f, m[2])))
  return out
}

const escapeId = (id) => id.replace(/\$/g, '\\$')
const stmtsOf = new Map()
const starTargets = new Map() // plain `export * from`: names pass through
const exposed = new Set() // modules whose namespace is taken whole (import * as, export * as, import())
for (const f of text.keys()) {
  const src = text.get(f)
  stmtsOf.set(f, parseStatements(f, src))
  const resolveAll = (re) => [...src.matchAll(re)].map((x) => resolveSpec(f, x[1])).filter(Boolean)
  starTargets.set(f, resolveAll(/\bexport\s*\*\s*from\s*['"]([^'"\n]+)['"]/g))
  for (const t of [
    ...resolveAll(/\bexport\s*\*\s*as\s+[\w$]+\s*from\s*['"]([^'"\n]+)['"]/g),
    ...resolveAll(/\bimport\s*\*\s*as\s+[\w$]+\s*from\s*['"]([^'"\n]+)['"]/g),
    ...resolveAll(/\bimport\(\s*['"]([^'"\n]+)['"]\s*\)/g),
  ])
    exposed.add(t)
}
for (let grew = true; grew; ) {
  grew = false
  for (const f of [...exposed])
    for (const t of starTargets.get(f) ?? [])
      if (!exposed.has(t)) {
        exposed.add(t)
        grew = true
      }
}

// The names each file uses for the object: its declaration, then every file
// that imports or re-exports it by name, to a fixed point. Star re-exports
// pass every name of their target through.
function denotingGraph(name, declFile) {
  const g = new Map()
  const add = (f, n) => {
    if (!g.has(f)) g.set(f, new Set())
    const s = g.get(f)
    if (s.has(n)) return false
    s.add(n)
    return true
  }
  const has = (f, n) => g.get(f)?.has(n) ?? false
  add(declFile, name)
  for (let changed = true; changed; ) {
    changed = false
    for (const f of text.keys()) {
      for (const st of stmtsOf.get(f)) {
        if (st.opaque || !st.target) continue
        for (const p of st.parts) if (has(st.target, p.orig)) changed = add(f, p.name) || changed
      }
      for (const t of starTargets.get(f) ?? []) for (const n of g.get(t) ?? []) changed = add(f, n) || changed
    }
  }
  return g
}
// The literal values `ident` can hold at each `objName[ident]` read in src, or
// null. Proven only when every mention of ident is one of: its one
// `const ident = 'literal'`, its one `for (const ident of ['literal', ...])`, or
// the index of an `objName[ident]` read. Any other mention (a parameter, a let,
// a property, a second binding) makes it unprovable.
function provenIndexValues(src, objName, ident) {
  let bindings = 0
  let values = null
  for (const o of src.matchAll(new RegExp(`(?<![\\w$])${escapeId(ident)}(?![\\w$])`, 'g'))) {
    const i = o.index
    const before = src.slice(Math.max(0, i - 80), i)
    const after = src.slice(i + ident.length, i + ident.length + 400)
    if (/(?<![\w$.])for\s*\(\s*const\s+$/.test(before)) {
      values = literalArrayAfter(src, i + ident.length)
      if (values === null) return null
      bindings++
    } else if (/(?<![\w$.])const\s+$/.test(before)) {
      const lit = /^\s*=\s*(['"])([^'"\\\n\r]*)\1\s*(?=[;\r\n]|$)/.exec(after)
      if (!lit) return null
      values = [lit[2]]
      bindings++
    } else if (new RegExp(`(?<![\\w$.])${escapeId(objName)}\\s*(?:\\?\\.)?\\s*\\[\\s*$`).test(before) && /^\s*\]/.test(after)) {
      // an index read of the object: not a binding
    } else return null
  }
  return bindings === 1 ? values : null
}
// src[pos..] is ` of [ 'a', "b" ] )`: the literal strings, or null.
function literalArrayAfter(src, pos) {
  const head = /^\s+of\s*\[/.exec(src.slice(pos, pos + 200))
  if (!head) return null
  let j = pos + head[0].length
  const values = []
  const skipWs = () => {
    while (j < src.length && /\s/.test(src[j])) j++
  }
  for (;;) {
    skipWs()
    if (src[j] === ']') {
      j++
      break
    }
    const lit = /(['"])([^'"\\\n\r]*)\1/y
    lit.lastIndex = j
    const lm = lit.exec(src)
    if (!lm) return null
    values.push(lm[2])
    j = lit.lastIndex
    skipWs()
    if (src[j] === ',') {
      j++
      continue
    }
    if (src[j] === ']') {
      j++
      break
    }
    return null
  }
  return /^\s*\)/.test(src.slice(j, j + 50)) ? values : null
}

// Reads of the object `name` declared in declFile at declIdx. Reported keys are
// the ones read by key; dynamic means some use cannot be followed, so no key
// of the object may be reported.
function objectReads(name, declFile, declIdx, declaredKeys) {
  const g = denotingGraph(name, declFile)
  const out = { dynamic: false, keys: new Set() }
  for (const f of g.keys()) if (exposed.has(f)) return { dynamic: true, keys: out.keys }
  for (const [f, src] of text) {
    const names = new Set([name, ...(g.get(f) ?? [])])
    for (const X of names) {
      for (const occ of src.matchAll(new RegExp(`(?<![\\w$])${escapeId(X)}(?![\\w$])`, 'g'))) {
        const i = occ.index
        if (f === declFile && X === name && i === declIdx) continue
        const stmt = stmtsOf.get(f).find((st) => i >= st.s && i < st.e)
        if (stmt) {
          // An import or export specifier: a use only when it binds a name the
          // graph does not follow (an alias of something unresolved or unknown).
          if (stmt.opaque) out.dynamic = true
          const p = stmt.parts.find((q) => i >= q.s && i < q.e)
          if (p && !(stmt.target && g.get(stmt.target)?.has(p.orig)) && p.aliased) out.dynamic = true
          continue
        }
        if (src[i - 1] === '.' && src.slice(i - 3, i) !== '...') continue // another object's property
        if (src.slice(i - 3, i) === '...') {
          out.dynamic = true
          continue
        }
        const after = src.slice(i + X.length, i + X.length + 400)
        let pm = /^\s*(?:\?\.|\.)\s*([A-Za-z_$][\w$]*)/.exec(after)
        if (pm) {
          if (declaredKeys.has(pm[1])) out.keys.add(pm[1])
          else out.dynamic = true // undeclared property: a prototype method or an unknown key
          continue
        }
        pm = /^\s*(?:\?\.)?\s*\[\s*(['"])([^'"\n]*)\1\s*\]/.exec(after)
        if (pm) {
          if (declaredKeys.has(pm[2])) out.keys.add(pm[2])
          else out.dynamic = true
          continue
        }
        pm = /^\s*(?:\?\.)?\s*\[\s*([A-Za-z_$][\w$]*)\s*\]/.exec(after)
        if (pm) {
          const vals = provenIndexValues(src, X, pm[1])
          if (vals === null) out.dynamic = true
          else for (const v of vals) if (declaredKeys.has(v)) out.keys.add(v)
          continue
        }
        out.dynamic = true
      }
    }
  }
  return out
}

console.log('\n== 5. keys of module-level object constants never read by key')
const maskedAll = new Map([...text].map(([f, src]) => [f, maskComments(src)]))
const constRe = /^(?:export\s+)?const\s+([A-Za-z_$][\w$]*)\s*=\s*\{/gmd
for (const f of srcFiles) {
  if (isTest(f) || isGenerated(f)) continue
  const m = maskedAll.get(f)
  const code = blankLiterals(m)
  for (const decl of code.matchAll(constRe)) {
    const open = decl.index + decl[0].length - 1
    const close = skipGroup(m, open)
    if (close >= m.length || !/^\s*(?:;|\r?\n|$)/.test(m.slice(close))) continue
    if (hasCodeSlash(m, open + 1, close - 1)) continue
    const keys = []
    for (const [s, e] of topLevelEntries(m, open + 1, close - 1)) {
      const seg = m.slice(s, e)
      const km = /^\s*(?:(?:async\s+|get\s+|set\s+)?\*?\s*)?(?:([A-Za-z_$][\w$]*)|'([^']*)'|"([^"]*)")\s*(?=[:(]|$)/.exec(seg)
      if (!km) continue // spread, computed key, or empty entry
      keys.push({ key: km[1] ?? km[2] ?? km[3], idx: s + (seg.length - seg.trimStart().length) })
    }
    if (keys.length === 0) continue
    const declaredKeys = new Set(keys.map((k) => k.key))
    const reads = objectReads(decl[1], f, decl.indices[1][0], declaredKeys)
    if (reads.dynamic) continue
    for (const { key, idx } of keys) {
      if (reads.keys.has(key)) continue
      const line = m.slice(0, idx).split('\n').length
      finding(5, `  ${rel(f)}:${line}: ${decl[1]}.${key}`)
    }
  }
}

// ---- 6. routes the router can open that no shipped source navigates to ----
// A route is the name in a `{ name: '<lit>' }` literal returned by a function that
// takes a parameter, reads a hash or path, and tests a string (the parser).
// Its producers are the literals in source that spell the route as a hash or path:
//   direct:    `/NAME…` or `#/NAME…` (a literal or a template head);
//   back form: `NAME/…` returned by a function whose result some call site joins
//              to '/' or '#/' (`'/' + matchPath(id)`), or joined to '/' directly.
// A literal that is only tested (startsWith, ===, …), an import specifier, or a
// comment is not a producer, and neither is the parser's own `{ name }` literal.
// A test file that imports the parser is a parse test, not a producer. A producer
// found only in other test files is reported as test-only and does not make the
// route live. A sink fed by a value that is not a literal (a restored hash) adds
// nothing, so the route stays unreachable. The route's exclusive view is the one
// component whose only render sits in a `{#if|:else if}` branch testing
// `name === '<lit>'`. A literal argument of a sink or a wrapper is a producer by
// the direct rule; a wrapper needs no rule of its own.
console.log('\n== 6. routes the router can open that no shipped source navigates to')
const isTestPath = (f) => isTest(f) || /\.test\.[\w.]+$/.test(f)
const codeCache = new Map()
// Code of a file with comments blanked (strings kept). Svelte markup comments too.
function codeOf(f) {
  if (!codeCache.has(f)) {
    let s = text.get(f)
    if (f.endsWith('.svelte')) s = s.replace(/<!--[\s\S]*?-->/g, (c) => c.replace(/[^\n]/g, ' '))
    codeCache.set(f, maskComments(s))
  }
  return codeCache.get(f)
}
const lineOf = (src, i) => src.slice(0, i).split('\n').length
const prodFiles = srcFiles.filter((f) => !isTestPath(f) && !isGenerated(f) && !f.endsWith('.d.ts'))
const scanFiles = [...prodFiles, ...[...text.keys()].filter((f) => isTestPath(f) && !isGenerated(f))]
// Function bodies in masked code: { name, params, start, end } with start/end on the braces.
const FN_RE = /\bfunction\s*\*?\s*([\w$]*)\s*\(([^()]*)\)\s*\{|\b(?:const|let|var)\s+([\w$]+)\s*=\s*(?:async\s+)?\(([^()]*)\)\s*=>\s*\{/g
function functionsIn(m) {
  const out = []
  for (const x of m.matchAll(FN_RE)) {
    const open = x.index + x[0].length - 1
    out.push({ name: x[1] ?? x[3] ?? '', params: (x[2] ?? x[4] ?? '').trim(), start: open, end: skipGroup(m, open) })
  }
  return out
}
function innermostFn(fns, pos) {
  let best = null
  for (const f of fns) if (f.start < pos && pos < f.end && (!best || f.start > best.start)) best = f
  return best
}
// String and template literal tokens of masked code: { pos, value } where value is the
// text before a template's first substitution. Quoted strings end at a newline, so an
// apostrophe in markup prose cannot swallow the rest of a svelte file.
function literalTokens(m) {
  const out = []
  for (let i = 0; i < m.length; ) {
    const c = m[i]
    if (c === '`') {
      const end = skipTemplate(m, i)
      const body = m.slice(i + 1, end - 1)
      const cut = body.indexOf('${')
      out.push({ pos: i, value: cut < 0 ? body : body.slice(0, cut) })
      i = end
    } else if (c === '"' || c === "'") {
      let j = i + 1
      while (j < m.length && m[j] !== c && m[j] !== '\n') j += m[j] === '\\' ? 2 : 1
      out.push({ pos: i, value: m.slice(i + 1, j) })
      i = m[j] === c ? j + 1 : j
    } else if (c === '/' && regexStartsAt(m, i)) i = skipRegex(m, i)
    else i++
  }
  return out
}
const STRING_TEST_BEFORE = /(?:\b(?:startsWith|endsWith|includes|indexOf|match|test)\(\s*|[=!]==\s*|\bname\s*:\s*)$/
const IMPORT_BEFORE = /(?:\bfrom|\bimport)\s*\(?\s*$/
// The parser: `{ name: '<lit>' }` returned from a function that reads a hash or path and tests a string.
const routes = new Map() // route name -> first parser literal { file, line }
const parserFiles = new Set()
for (const f of prodFiles) {
  const m = codeOf(f)
  const fns = functionsIn(m)
  for (const x of m.matchAll(/\{\s*name\s*:\s*(['"])([^'"\n]+)\1/g)) {
    const fn = innermostFn(fns, x.index)
    if (!fn || !fn.params) continue
    const body = m.slice(fn.start, fn.end)
    if (!/\.(?:startsWith|endsWith|match|test|includes)\(|[=!]==/.test(body) || !/\b(?:hash|path)\b/.test(body)) continue
    parserFiles.add(f)
    if (!routes.has(x[2])) routes.set(x[2], { file: f, line: lineOf(m, x.index) })
  }
}
const importsParser = (f) => (edges.get(f) ?? []).some((d) => parserFiles.has(d))
// Back form: `NAME/` is a route only when it is joined to a leading slash, directly or through
// the function that returns it (some call site writes '/' + fn(…) or `/${fn(…)}`).
function backFormJoined(m, t, fns) {
  const before = m.slice(Math.max(0, t.pos - 40), t.pos)
  if (/(['"`])#?\/\1\s*\+\s*$/.test(before)) return true
  if (!/\breturn\s*\(?\s*$/.test(before)) return false
  const fn = innermostFn(fns, t.pos)
  if (!fn || !fn.name) return false
  const id = fn.name.replace(/\$/g, '\\$')
  const call = new RegExp(`(['"\`])#?\\/\\1\\s*\\+\\s*${id}\\s*\\(|\`#?\\/\\$\\{\\s*${id}\\s*\\(`)
  return prodFiles.some((g) => call.test(codeOf(g)))
}
const producers = new Map([...routes.keys()].map((r) => [r, []]))
for (const f of scanFiles) {
  if (isTestPath(f) && importsParser(f)) continue // a parse test
  const m = codeOf(f)
  const fns = functionsIn(m)
  for (const t of literalTokens(m)) {
    const before = m.slice(Math.max(0, t.pos - 30), t.pos)
    if (STRING_TEST_BEFORE.test(before) || IMPORT_BEFORE.test(before)) continue
    let name = null
    const direct = /^#?\/([A-Za-z][\w-]*)(?=\/|\?|$)/.exec(t.value)
    if (direct && routes.has(direct[1])) name = direct[1]
    else {
      const back = /^([A-Za-z][\w-]*)\//.exec(t.value)
      if (back && routes.has(back[1]) && backFormJoined(m, t, fns)) name = back[1]
    }
    if (name) producers.get(name).push({ file: f, line: lineOf(m, t.pos), test: isTestPath(f) })
  }
}
// The component a `{#if|:else if}` branch renders for `name === '<lit>'`: every component tag
// inside the branch, up to its `{:else…}` or `{/if}` at the same depth.
function branchEnd(m, from) {
  const re = /\{#\w+|\{\/\w+\}|\{:else\b/g
  re.lastIndex = from
  let depth = 0
  for (let x; (x = re.exec(m)); ) {
    if (x[0].startsWith('{#')) depth++
    else if (x[0].startsWith('{/')) {
      if (depth === 0) return x.index
      depth--
    } else if (depth === 0) return x.index
  }
  return m.length
}
const importMaps = new Map()
function importsOfFile(f) {
  if (!importMaps.has(f)) {
    const map = new Map()
    for (const x of text.get(f).matchAll(/import\s+([^;]*?)\s+from\s*['"]([^'"\n]+)['"]/g)) {
      const target = resolveSpec(f, x[2])
      if (!target) continue
      for (const n of x[1].replace(/[{}]/g, ' ').split(/[\s,]+/)) if (n && n !== 'as' && n !== 'type') map.set(n, target)
    }
    importMaps.set(f, map)
  }
  return importMaps.get(f)
}
const svelteProd = prodFiles.filter((f) => f.endsWith('.svelte'))
const viewCandidates = []
for (const f of svelteProd) {
  const m = codeOf(f)
  for (const b of m.matchAll(/\{\s*(?:#if|:else\s+if)\s+([^}]*)\}/g)) {
    const c = /(?:^|[^\w$])(?:[\w$]+\.)*name\s*===\s*(['"])([^'"\n]+)\1/.exec(b[1])
    if (!c || !routes.has(c[2])) continue
    const from = b.index + b[0].length
    const body = m.slice(from, branchEnd(m, from))
    for (const t of body.matchAll(/<([A-Z][\w$]*)[\s/>]/g)) {
      const target = importsOfFile(f).get(t[1])
      if (target) viewCandidates.push({ route: c[2], file: f, pos: from + t.index, comp: t[1], target })
    }
  }
}
// Every render tag of the component, in the files that import that very module.
function renderSites(comp, target) {
  const sites = []
  for (const g of svelteProd) {
    if (importsOfFile(g).get(comp) !== target) continue
    for (const t of codeOf(g).matchAll(new RegExp(`<${comp.replace(/\$/g, '\\$')}[\\s/>]`, 'g'))) sites.push({ file: g, pos: t.index })
  }
  return sites
}
const exclusiveView = (v) => {
  const sites = renderSites(v.comp, v.target)
  return sites.length === 1 && sites[0].file === v.file && sites[0].pos === v.pos
}
for (const [route, parsed] of routes) {
  const all = producers.get(route)
  if (all.some((p) => !p.test)) continue
  const view = viewCandidates.find((v) => v.route === route && exclusiveView(v))
  let s = `  ${rel(parsed.file)}:${parsed.line}: route '${route}' has no producer in shipped source`
  s += view ? `; exclusive view ${rel(view.target)} (${rel(view.file)}:${lineOf(codeOf(view.file), view.pos)})` : '; no exclusive view'
  if (all.length) s += `; test-only producer ${rel(all[0].file)}:${all[0].line}`
  finding(6, s)
}

// ---- 7. builtin components nothing reaches ----
// The registry is read from builtins/panels.js with the shapes the source
// generator reads (scripts/gen-builtin-sources.mjs panelRegistry) — copied,
// not imported: that module loads the Svelte compiler at import time, and
// this scan must run without node_modules.
function parseBuiltinPanels() {
  const p = path.join(srcDir, 'lib', 'builtins', 'panels.js')
  if (!fs.existsSync(p)) return { err: 'builtins/panels.js is absent' }
  const src = fs.readFileSync(p, 'utf8')
  const consts = new Map()
  for (const m of src.matchAll(/(?:export )?const (\w+) = '([^']+)';/g)) consts.set(m[1], m[2])
  const imports = new Map()
  for (const m of src.matchAll(/import (\w+) from '(\.\/[^']+\.svelte)';/g)) imports.set(m[1], m[2])
  const start = src.indexOf('export const BUILTIN_PANELS = Object.freeze({')
  if (start < 0) return { err: 'BUILTIN_PANELS not found' }
  const body = src.slice(start, src.indexOf('});', start))
  const ids = []
  for (const m of body.matchAll(/^\s*(\[(\w+)\]|'([^']+)'):\s*(\w+),?\s*$/gm)) {
    const id = m[2] ? consts.get(m[2]) : m[3]
    const file = imports.get(m[4])
    if (!id) return { err: `no id constant for ${m[2]}` }
    if (!file) return { err: `${m[4]} is not imported from a .svelte file` }
    ids.push({ id, file })
  }
  if (ids.length === 0) return { err: 'BUILTIN_PANELS has no entries' }
  return { ids, consts }
}

// childNames is the <spectra.Child name="…"> literals of one file: the ids a
// composer mounts. The tag is bounded at its own '>', so a name in a later
// tag can never be read as this one's.
function childNames(f) {
  const src = text.get(f)
  if (!src) return []
  const out = []
  for (const m of src.matchAll(/<spectra\.Child\b/g)) {
    const gt = src.indexOf('>', m.index)
    if (gt < 0) break
    const nm = /\bname\s*=\s*["']([^"']+)["']/.exec(src.slice(m.index, gt))
    if (nm) out.push(nm[1])
  }
  return out
}

console.log('\n== 7. builtin components nothing reaches')
const panels = parseBuiltinPanels()
const registryIds = new Set()
const panelsNotes = []
if (panels.err) {
  panelsNotes.push(`the builtin component registry could not be read (${panels.err}); builtin components are unchecked, never dead.`)
} else {
  const fileOf = new Map()
  for (const { id, file } of panels.ids) {
    registryIds.add(id)
    fileOf.set(id, path.join(srcDir, 'lib', 'builtins', file.replace(/^\.\//, '')))
  }
  // Mount sites: a surface's SURFACE_DEFAULT value and a literal
  // builtinPanelById(…) key. A <spectra.Child> inside a composer counts only
  // once that composer's own id is live, so the set closes by recursion.
  const live = new Set()
  const consts = panels.consts
  for (const f of prodFiles) {
    const src = text.get(f)
    if (!src) continue
    for (const m of src.matchAll(/builtinPanelById\(\s*["']([^"']+)["']\s*\)/g)) live.add(m[1])
    const sd = /\bSURFACE_DEFAULT\s*=\s*\{([\s\S]{0,600}?)\}/.exec(src)
    if (sd) {
      for (const e of sd[1].matchAll(/['"]?[\w$-]+['"]?\s*:\s*(?:['"]([^'"]+)['"]|([A-Za-z_$][\w$]*))/g)) {
        const v = e[1] ?? consts.get(e[2])
        if (v) live.add(v)
      }
    }
  }
  for (let grew = true; grew;) {
    grew = false
    for (const id of [...live]) {
      const f = fileOf.get(id)
      if (!f) continue
      for (const c of childNames(f)) if (registryIds.has(c) && !live.has(c)) {
        live.add(c)
        grew = true
      }
    }
  }
  for (const { id, file } of panels.ids) {
    const abs = fileOf.get(id)
    if (!fs.existsSync(abs)) {
      finding(7, `  ${rel(abs)}: registered builtin ${id} has no component file (nothing can mount it)`)
    } else if (!live.has(id)) {
      // Q2: the Component Builder can place any registered builtin, so an
      // unmounted id is placed-by-a-user-away — a note, never a finding.
      panelsNotes.push(`registered builtin ${id} (${rel(abs)}) has no shipped mount site; the Component Builder can place any registered builtin, so placement counts as a reference. Not reported as a finding.`)
    }
  }
  // A component file under builtins/ that neither the module graph reaches
  // nor a mount does. Section 1 owns module reachability and already reports
  // every file it would flag, so the only rows left here are the ones it
  // skips (a generated or test-path file): dedupe, never double-report.
  for (const f of srcFiles) {
    if (!f.endsWith('.svelte') || !f.includes(`${path.sep}builtins${path.sep}`)) continue
    if (reach.has(f) || registryIds.size === 0) continue
    if (!isTest(f) && !isGenerated(f) && !f.endsWith('.d.ts')) continue // section 1 reports it
    finding(7, `  ${rel(f)}`)
  }
}

for (const n of panelsNotes) console.error(`deadscan: note: ${n}`)

// ---- 8. registry / seed parity: panels.js ids vs the components seeds ----
// Both directions. The seed list is the schema's own text; when it is not
// there to read the claim cannot be made, so the section is a note — the
// section-4 precedent, unchecked, never dead.
console.log('\n== 8. builtin component registry vs the components seed (both directions)')
const schemaPath = path.join(root, '..', 'internal', 'store', 'schema.sql')
if (!fs.existsSync(schemaPath)) {
  console.error('note: internal/store/schema.sql is absent; the builtin component registry and the components seed cannot be compared — unchecked, never dead.')
} else if (panels.err) {
  console.error(`note: the builtin component registry could not be read (${panels.err}); registry/seed parity is unchecked, never dead.`)
} else {
  const seed = new Set()
  const schema = fs.readFileSync(schemaPath, 'utf8')
  // Every tuple of every INSERT into the table: the statement ends at the
  // first ';' outside a string, so a source body holding one cannot cut it.
  for (const m of schema.matchAll(/INSERT OR IGNORE INTO components\b/g)) {
    const v = schema.indexOf('VALUES', m.index)
    if (v < 0) continue
    let inStr = false
    let j = v + 'VALUES'.length
    for (; j < schema.length; j++) {
      const c = schema[j]
      if (inStr) {
        if (c === "'") {
          if (schema[j + 1] === "'") j++
          else inStr = false
        }
      } else if (c === "'") inStr = true
      else if (c === ';') break
    }
    for (const t of schema.slice(v, j).matchAll(/\('([^']*)'/g)) seed.add(t[1])
  }
  if (seed.size === 0) {
    console.error('note: the schema carries no components seed rows; registry/seed parity is unchecked, never dead.')
  } else {
    for (const { id, file } of panels.ids) {
      if (!seed.has(id)) finding(8, `  src/lib/builtins/${file.replace(/^\.\//, '')}: registered builtin ${id} has no components seed row`)
    }
    const registered = new Set(registryIds)
    for (const name of [...seed].sort()) {
      if (!registered.has(name)) finding(8, `  internal/store/schema.sql: components seed ${name} has no registry entry in builtins/panels.js`)
    }
  }
}

const total = [...findings.values()].reduce((a, b) => a + b, 0)
if (total > 0) {
  process.exitCode = 1
  const bySection = [...findings].map(([s, n]) => `section ${s}: ${n}`).join(', ')
  console.error(`deadscan: ${total} candidate(s) (${bySection}). Exit 1.`)
  console.error('A flagged item is a candidate, not a verdict. Check it by hand before deleting anything.')
  console.error('The rules in this scanner are the only way to clear a finding. Never add an exception list or an allowlist entry, an ignore entry, a name list, or a special case for a package or a class name.')
  console.error('A false positive is a bug in the scanner: teach it the real use by a general rule (for example, a class added by an installed dependency is found by scanning that dependency\'s shipped JavaScript), never by changing the flagged code.')
  console.error('A missed dead item is also a scanner bug: add a general detection rule that proves it.')
  console.error('The scanner must not depend on which app it runs in: no names from this repo. A failing scan blocks the full test suite.')
}
