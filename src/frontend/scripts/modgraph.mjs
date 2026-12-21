// modgraph.mjs — THE frontend module-graph reader: the source walk, the text
// index, and static import resolution (bare import/export-from, bare import,
// literal dynamic import(), literal new URL()). Shared by deadscan.mjs
// (reachability from the app entry) and test-select.mjs (test selection), so
// the two never disagree about what a file imports. Stdlib only; every
// function is a pure read of the tree it is handed.
//
// A computed specifier (import(`…`), import.meta.glob, a variable path) matches
// none of the patterns — callers treat a file carrying one as opaque rather
// than assuming it has no dependencies.
import fs from 'node:fs'
import path from 'node:path'

// The file kinds the reader indexes: app and test modules, Svelte, TS.
export const SOURCE_EXTS = /\.(m?js|svelte|ts)$/

// Recursively collect files under dir, skipping build and dependency outputs.
export function walk(dir, out = [], exts = SOURCE_EXTS) {
  if (!fs.existsSync(dir)) return out
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    if (['node_modules', 'dist', 'bindings'].includes(e.name)) continue
    const p = path.join(dir, e.name)
    if (e.isDirectory()) walk(p, out, exts)
    else if (exts.test(e.name)) out.push(p)
  }
  return out
}

// The specifier patterns, in the order a file's text is scanned.
export const SPEC_PATTERNS = [
  /(?:^|[\s;])(?:import|export)\s[^'"`;]*?from\s*['"]([^'"]+)['"]/gm,
  /(?:^|[\s;])import\s*['"]([^'"]+)['"]/gm,
  /import\(\s*['"]([^'"]+)['"]\s*\)/g,
  /new URL\(\s*['"]([^'"]+)['"]/g,
]

// Read every indexed file into memory: absolute path -> source text.
export function readText(files) {
  const text = new Map()
  for (const f of files) text.set(f, fs.readFileSync(f, 'utf8'))
  return text
}

// Resolve a relative specifier from a file against the index. Bare package
// specifiers and specifiers matching no indexed file resolve to null.
export function resolveSpecIn(text, from, spec) {
  if (!spec.startsWith('.')) return null
  const base = path.resolve(path.dirname(from), spec)
  for (const c of [base, `${base}.js`, `${base}.mjs`, `${base}.svelte`, path.join(base, 'index.js')])
    if (text.has(c)) return c
  return null
}

// Every relative specifier of one file, split into what the index resolved and
// what it did not. The unresolved list is how a consumer marks a module opaque
// instead of believing it has no dependencies.
export function depsIn(text, file) {
  const src = text.get(file)
  const resolved = []
  const unresolved = []
  for (const re of SPEC_PATTERNS) {
    re.lastIndex = 0
    let m
    while ((m = re.exec(src))) {
      const spec = m[1]
      if (!spec.startsWith('.')) continue // package specifier: outside our graph
      const r = resolveSpecIn(text, file, spec)
      if (r) resolved.push(r)
      else unresolved.push(spec)
    }
  }
  return { resolved, unresolved }
}
