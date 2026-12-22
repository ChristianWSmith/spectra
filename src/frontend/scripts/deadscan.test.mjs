// Tests for the section 5 key scan in deadscan.mjs. The script runs top-level
// code against process.cwd(), so each test writes a fixture tree to a temp
// directory and runs the script there.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SCRIPT = path.join(path.dirname(fileURLToPath(import.meta.url)), 'deadscan.mjs')

// Runs the scan on a fixture tree; returns exit status, the section 5 keys reported
// (as "OBJ.key"), and stderr.
function runScan(files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'deadscan-'))
  try {
    for (const [rel, body] of Object.entries(files)) {
      const p = path.join(root, rel)
      fs.mkdirSync(path.dirname(p), { recursive: true })
      fs.writeFileSync(p, body)
    }
    const r = spawnSync(process.execPath, [SCRIPT], { cwd: root, encoding: 'utf8' })
    return { status: r.status, stdout: r.stdout, stderr: r.stderr }
  } finally {
    fs.rmSync(root, { recursive: true, force: true })
  }
}

function scan(files) {
  const r = runScan(files)
  const section = r.stdout.slice(r.stdout.indexOf('== 5.'))
  const keys = section
    .split('\n')
    .filter((l) => /^  src\//.test(l))
    .map((l) => l.trim().replace(/^src\/[^:]+:\d+: /, ''))
  return { status: r.status, keys, stderr: r.stderr }
}

const DEAD = 'export const DEAD = { used: 1, dead: 2 }\n'
// Entry point for fixtures that must be clean on every section (section 1 flags unreachable modules, section 3 unused names).
const MAIN = "import { v } from './reader.js'\nconsole.log(v)\n"

test('a key no file reads is reported and the scan exits 1', () => {
  const r = scan({
    'src/consts.js': DEAD,
    'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD.used\n",
  })
  assert.equal(r.status, 1)
  assert.deepEqual(r.keys, ['DEAD.dead'])
  assert.match(r.stderr, /candidate, not a verdict/)
  assert.match(r.stderr, /Never add an exception list or an allowlist entry/)
})

test('an object whose keys are all read is clean and exits 0', () => {
  const r = scan({
    'src/consts.js': DEAD,
    'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = [DEAD.used, DEAD.dead]\n",
    'src/main.js': MAIN,
  })
  assert.equal(r.status, 0)
  assert.deepEqual(r.keys, [])
})

// Each read form must keep its key alive and leave the unread sibling reported.
const READ_FORMS = [
  ['dot read', { 'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD.used\n" }],
  ['optional-chain read', { 'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD?.used\n" }],
  ['single-quoted bracket read', { 'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD['used']\n" }],
  ['double-quoted bracket read', { 'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD[\"used\"]\n" }],
  ['optional bracket read', { 'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD?.['used']\n" }],
  ['read through an import alias', { 'src/reader.js': "import { DEAD as D } from './consts.js'\nexport const v = D.used\n" }],
  ['read through a named barrel', { 'src/barrel.js': "export { DEAD } from './consts.js'\n", 'src/reader.js': "import { DEAD } from './barrel.js'\nexport const v = DEAD.used\n" }],
  ['read through a star barrel', { 'src/barrel.js': "export * from './consts.js'\n", 'src/reader.js': "import { DEAD } from './barrel.js'\nexport const v = DEAD.used\n" }],
  ['read through a renamed barrel', { 'src/barrel.js': "export { DEAD as D2 } from './consts.js'\n", 'src/reader.js': "import { D2 } from './barrel.js'\nexport const v = D2.used\n" }],
  ['read through an aliased barrel import', { 'src/barrel.js': "export * from './consts.js'\n", 'src/reader.js': "import { DEAD as Q } from './barrel.js'\nexport const v = Q.used\n" }],
  ['read after a regex with // on the same line', { 'src/reader.js': "import { DEAD } from './consts.js'\nconst re = /a\\/\\//; export const v = DEAD.used\n" }],
]
for (const [label, extra] of READ_FORMS) {
  test(`${label} keeps the read key alive`, () => {
    const r = scan({ 'src/consts.js': DEAD, ...extra })
    assert.equal(r.status, 1)
    assert.deepEqual(r.keys, ['DEAD.dead'])
  })
}

test('a dynamic read with an unknown index is not reported by default', () => {
  const r = scan({
    'src/consts.js': DEAD,
    'src/reader.js': "import { DEAD } from './consts.js'\nexport function get(name) { return DEAD[name] }\n",
    'src/main.js': "import { get } from './reader.js'\nconsole.log(get('used'))\n",
  })
  assert.equal(r.status, 0)
  assert.deepEqual(r.keys, [])
})

test('a template-literal index is treated as dynamic', () => {
  const r = scan({
    'src/consts.js': DEAD,
    'src/reader.js': "import { DEAD } from './consts.js'\nexport const v = DEAD[`used`]\n",
  })
  assert.deepEqual(r.keys, [])
})

test('a namespace import makes its module silent', () => {
  const r = scan({
    'src/consts.js': DEAD,
    'src/reader.js': "import * as C from './consts.js'\nexport const v = C.DEAD.used\n",
  })
  assert.deepEqual(r.keys, [])
})

test('an index proven to be one literal reports only the other keys', () => {
  const r = scan({
    'src/consts.js': 'export const SEL = { alpha: 1, beta: 2, gamma: 3 }\n',
    'src/reader.js': "import { SEL } from './consts.js'\nexport function pick() { const k = 'alpha'; return SEL[k] }\n",
  })
  assert.deepEqual(r.keys, ['SEL.beta', 'SEL.gamma'])
})

test('an index over a literal for-of array reports only the other keys', () => {
  const r = scan({
    'src/consts.js': 'export const FO = { alpha: 1, beta: 2, gamma: 3 }\n',
    'src/reader.js': "import { FO } from './consts.js'\nexport function all() { for (const k of ['beta', 'gamma']) FO[k] }\n",
  })
  assert.deepEqual(r.keys, ['FO.alpha'])
})

test('an index that is a parameter is not proven', () => {
  const r = scan({
    'src/consts.js': 'export const PA = { alpha: 1, beta: 2 }\n',
    'src/reader.js': "import { PA } from './consts.js'\nexport function g(k) { return PA[k] }\n",
  })
  assert.deepEqual(r.keys, [])
})

test('an object with a regex or division in its body is not analysed', () => {
  const r = scan({
    'src/consts.js': 'export const RX = { a: /x\\/y/, b: 2 }\nexport const DV = { a: 4 / 2, b: 1 }\n',
  })
  assert.deepEqual(r.keys, [])
})

// ---- section 4: CSS classes, found by source text or by installed dependency JavaScript ----
const CSS_SECTION = (stdout) => stdout.slice(stdout.indexOf('== 4.'), stdout.indexOf('== 5.'))

test('a CSS class named only in an installed dependency JavaScript is not reported', () => {
  const r = runScan({
    'public/app.css': '.ghost-class { color: red }\n',
    'node_modules/fake-pkg/dist/index.js': "export function add(el) { el.classList.add('ghost-class') }\n",
  })
  assert.doesNotMatch(CSS_SECTION(r.stdout), /ghost-class/)
  assert.equal(r.status, 0)
})

test('a class named only by a scoped package the dependency tree ships is not reported', () => {
  const r = runScan({
    'public/app.css': '.runtime-drop-class { color: red }\n',
    'node_modules/@fake/runtime/dist/window.js': "const C = 'runtime-drop-class'\nel.classList.add(C)\n",
  })
  assert.doesNotMatch(CSS_SECTION(r.stdout), /runtime-drop-class/)
  assert.equal(r.status, 0)
})

test('a CSS class that no source and no dependency names is reported under section 4', () => {
  const r = runScan({
    'public/app.css': '.lonely-class { color: red }\n',
    'node_modules/fake-pkg/dist/index.js': "export const x = 'unrelated'\n",
  })
  assert.match(CSS_SECTION(r.stdout), /public\/app\.css: \.lonely-class/)
  assert.equal(r.status, 1)
  assert.match(r.stderr, /section 4: 1/)
})

test('clearing one class from a dependency does not clear its still-unmentioned sibling', () => {
  const r = runScan({
    'public/app.css': '.kept-by-dep { color: red }\n.orphan-class { color: blue }\n',
    'node_modules/fake-pkg/dist/index.js': "export function add(el) { el.classList.add('kept-by-dep') }\n",
  })
  const section = CSS_SECTION(r.stdout)
  assert.doesNotMatch(section, /kept-by-dep/)
  assert.match(section, /public\/app\.css: \.orphan-class/)
  assert.equal(r.status, 1)
  assert.match(r.stderr, /section 4: 1/)
})

test('a dependency file that is not JavaScript does not clear a class', () => {
  const r = runScan({
    'public/app.css': '.css-only-class { color: red }\n',
    'node_modules/fake-pkg/dist/index.d.ts': "export declare const x: 'css-only-class'\n",
  })
  assert.match(CSS_SECTION(r.stdout), /\.css-only-class/)
  assert.equal(r.status, 1)
})

// Without an installed dependency tree the claim "no dependency mentions it"
// cannot be made, so the class is reported as unchecked — an environment note,
// never a verdict on the code — and the scan stays clean.
test('a class with no installed dependency tree to search is not reported, and the reason is', () => {
  const r = runScan({ 'public/app.css': '.unverifiable-class { color: red }\n' })
  assert.doesNotMatch(CSS_SECTION(r.stdout), /unverifiable-class/)
  assert.equal(r.status, 0)
  assert.match(r.stderr, /not checked against installed dependencies/)
  assert.match(r.stderr, /no installed dependencies found/)
})

// A tree missing a package package.json declares is an install that has not been
// run — the same unprovable state, even though files exist to read.
test('a class with an incomplete installed dependency tree is not reported, and the gap is', () => {
  const r = runScan({
    'public/app.css': '.half-installed-class { color: red }\n',
    'package.json': JSON.stringify({ name: 'x', dependencies: { 'some-dep': '1.0.0' } }),
    'node_modules/other-pkg/index.js': "export const x = 'unrelated'\n",
  })
  assert.doesNotMatch(CSS_SECTION(r.stdout), /half-installed-class/)
  assert.equal(r.status, 0)
  assert.match(r.stderr, /1 of 1 declared dependencies are not installed/)
})

test('the failure message states the no-exception-lists rule', () => {
  const r = runScan({
    'public/app.css': '.lonely-class { color: red }\n',
    'node_modules/fake-pkg/index.js': "export const x = 'unrelated'\n",
  })
  assert.match(r.stderr, /Never add an exception list or an allowlist entry/)
  assert.match(r.stderr, /A flagged item is a candidate, not a verdict/)
})

// ---- section 6: routes the router can open that no shipped source navigates to ----
const ROUTE_LINES = (stdout) =>
  stdout
    .slice(stdout.indexOf('== 6.'))
    .split('\n')
    .filter((l) => /^  /.test(l))
const PARSER = [
  'export function parseHash(hash) {',
  "  const path = hash.replace(/^#/, '')",
  "  if (path.startsWith('/alpha')) return { name: 'alpha' }",
  "  if (path.startsWith('/beta')) return { name: 'beta' }",
  "  return { name: 'alpha' }",
  '}',
  '',
].join('\n')
const NAV = 'export function nav(hash) {\n  location.hash = hash\n}\n'
const APP = [
  '<script>',
  "  import Alpha from './lib/Alpha.svelte'",
  "  import Beta from './lib/Beta.svelte'",
  "  export let name = 'alpha'",
  '</script>',
  '',
  "{#if name === 'alpha'}",
  '  <Alpha />',
  "{:else if name === 'beta'}",
  '  <Beta />',
  '{/if}',
  '',
].join('\n')
// A clean base: the only producer is nav('/alpha') through the nav wrapper. Each test adds to it.
function routeFixture(mainExtra = '', more = {}) {
  return {
    'src/main.js': "import { parseHash } from './lib/router.js'\nimport { nav } from './lib/nav.js'\nimport App from './App.svelte'\nnav('/alpha')\nconsole.log(parseHash(location.hash), App)\n" + mainExtra,
    'src/lib/router.js': PARSER,
    'src/lib/nav.js': NAV,
    'src/App.svelte': APP,
    'src/lib/Alpha.svelte': '<p>alpha</p>\n',
    'src/lib/Beta.svelte': '<p>beta</p>\n',
    ...more,
  }
}

test('a parsed route with no producer and an exclusive view is flagged with the view', () => {
  const r = runScan(routeFixture())
  assert.equal(r.status, 1)
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /src\/lib\/router\.js:\d+: route 'beta' has no producer/)
  assert.match(lines[0], /exclusive view src\/lib\/Beta\.svelte \(src\/App\.svelte:\d+\)/)
})

test('a route navigated to through a wrapper sink in a non-test file is clean', () => {
  const r = runScan(routeFixture("nav('/beta')\n"))
  assert.equal(r.status, 0)
  assert.deepEqual(ROUTE_LINES(r.stdout), [])
})

test('a producer only in a test file is reported as test-only and does not make the route live', () => {
  const r = runScan(routeFixture('', { 'src/lib/nav.test.js': "import { nav } from './nav.js'\nnav('/beta')\n" }))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
  assert.match(lines[0], /test-only producer src\/lib\/nav\.test\.js:2/)
})

test('a producer only in a comment does not count', () => {
  const r = runScan(routeFixture("// nav('/beta') was here\n"))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
  assert.doesNotMatch(lines[0], /test-only/)
})

test('a back-form producer joined to a slash by its call site is clean', () => {
  const r = runScan(
    routeFixture("import { betaPath } from './lib/paths.js'\nnav('/' + betaPath(3))\n", {
      'src/lib/paths.js': "export function betaPath(id) {\n  return 'beta/' + id\n}\n",
    }),
  )
  assert.equal(r.status, 0)
  assert.deepEqual(ROUTE_LINES(r.stdout), [])
})

test('a restore sink fed by an untraceable value does not clear the route', () => {
  const r = runScan(
    routeFixture("import { restore } from './lib/restore.js'\nrestore({ hash: localStorage.getItem('h') })\n", {
      'src/lib/restore.js': 'export function restore(c) {\n  location.hash = c.hash\n}\n',
    }),
  )
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
  assert.equal(r.status, 1)
})

test("the parser's own name literals and its string tests are not producers", () => {
  const r = runScan(routeFixture('', { 'src/lib/router.js': PARSER }))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
  assert.doesNotMatch(lines[0], /test-only/)
})

test('a parse test that imports the parser is not a producer', () => {
  const r = runScan(
    routeFixture('', {
      'src/lib/router.test.js': "import { parseHash } from './router.js'\nparseHash('#/beta')\n",
    }),
  )
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.doesNotMatch(lines[0], /test-only/)
})

test('a word in UI prose without a leading slash is not a producer', () => {
  const r = runScan(routeFixture("console.log('beta page', 'Beta tab')\n"))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
})

// A storage key shaped like a back-form route is not a producer: it is never joined to a
// slash. Known limit: a back-form route whose call result is joined to '/' only through a
// variable (const p = fn(); '/' + p) is not seen, so that route is reported.
test('a storage key shaped like a back-form route that never reaches a slash join is not a producer', () => {
  const r = runScan(routeFixture("localStorage.setItem('beta/settings', '1')\n"))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 1)
  assert.match(lines[0], /route 'beta' has no producer/)
})

test('a template-literal head with the route as its first segment is a producer', () => {
  const r = runScan(routeFixture('nav(`/beta/${3}`)\n'))
  assert.equal(r.status, 0)
  assert.deepEqual(ROUTE_LINES(r.stdout), [])
})

// A hyphenated path segment names the unhyphenated route the parser returns ('/gamma-words'
// parses to 'gammawords'): the segment is a producer of that route, not an unknown one.
const HYPHEN_PARSER = PARSER.replace(
  "  return { name: 'alpha' }",
  "  if (path.startsWith('/gamma-words')) return { name: 'gammawords' }\n  return { name: 'alpha' }",
)
test('a hyphenated path segment that spells a parsed route (hyphens dropped) is a producer', () => {
  const r = runScan(routeFixture("nav('/beta')\nnav('/gamma-words/flash')\n", { 'src/lib/router.js': HYPHEN_PARSER }))
  assert.equal(r.status, 0)
  assert.deepEqual(ROUTE_LINES(r.stdout), [])
})

test('a hyphenated route with no producer is still flagged', () => {
  const r = runScan(routeFixture('', { 'src/lib/router.js': HYPHEN_PARSER }))
  const lines = ROUTE_LINES(r.stdout)
  assert.equal(lines.length, 2)
  assert.ok(lines.some((l) => /route 'gammawords' has no producer/.test(l)))
})

// ---- sections 7 and 8: the builtin component registry ----
// The registry, its mount sites and the components seed are checked with the
// same fixture shape as the rest of the scan, laid out like a checkout: the
// app lives in frontend/ (the scan's cwd) and internal/store/schema.sql sits
// beside it, which is the relative path the real run resolves from
// src/frontend.
function runScanCheckout(files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'deadscan-co-'))
  try {
    for (const [rel, body] of Object.entries(files)) {
      const p = path.join(root, rel)
      fs.mkdirSync(path.dirname(p), { recursive: true })
      fs.writeFileSync(p, body)
    }
    const r = spawnSync(process.execPath, [SCRIPT], { cwd: path.join(root, 'frontend'), encoding: 'utf8' })
    return { status: r.status, stdout: r.stdout, stderr: r.stderr }
  } finally {
    fs.rmSync(root, { recursive: true, force: true })
  }
}

const PANELS_JS = [
  "import Comp from './comp/Comp.svelte';",
  "import Child from './child/Child.svelte';",
  "const COMP_ID = 'comp-a';",
  "const CHILD_ID = 'comp-b';",
  'export const BUILTIN_PANELS = Object.freeze({',
  '  [COMP_ID]: Comp,',
  '  [CHILD_ID]: Child,',
  '});',
  'export function builtinPanelById(id) {',
  '  return Object.hasOwn(BUILTIN_PANELS, id) ? BUILTIN_PANELS[id] : null;',
  '}',
  '',
].join('\n')
// A mounted registry: comp-a is placed by a literal lookup, comp-b is mounted
// by comp-a, so both are live and neither section reports anything.
const MOUNTED = {
  'frontend/src/main.js': "import { first } from './mount.js'\nconsole.log(first)\n",
  'frontend/src/mount.js': "import { builtinPanelById } from './lib/builtins/panels.js'\nexport const first = builtinPanelById('comp-a')\n",
  'frontend/src/lib/builtins/panels.js': PANELS_JS,
  'frontend/src/lib/builtins/comp/Comp.svelte': '<script>\n  let label = \'a\';\n</script>\n<p>{label}</p>\n<spectra.Child name="comp-b" />\n',
  'frontend/src/lib/builtins/child/Child.svelte': '<p>b</p>\n',
}
// The lines of one numbered section of the report.
function sectionLines(stdout, head, tail) {
  const from = stdout.indexOf(head)
  const to = tail ? stdout.indexOf(tail, from) : stdout.length
  return stdout
    .slice(from < 0 ? 0 : from, to < 0 ? undefined : to)
    .split('\n')
    .slice(1)
    .filter((l) => l.startsWith('  '))
}

test('a mounted registry with a matching seed is clean on both sections', () => {
  const r = runScanCheckout({
    ...MOUNTED,
    'internal/store/schema.sql':
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-a', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-b', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n",
  })
  assert.equal(r.status, 0)
  assert.deepEqual(sectionLines(r.stdout, '== 7.', '== 8.'), [])
  assert.deepEqual(sectionLines(r.stdout, '== 8.'), [])
  assert.doesNotMatch(r.stderr, /has no shipped mount site/)
})

// A registry entry whose component file is gone cannot be mounted by anyone:
// the file the id names does not exist, so nothing reaches it.
test('a registered builtin whose component file is absent is reported', () => {
  const r = runScanCheckout({
    ...MOUNTED,
    'frontend/src/lib/builtins/panels.js': PANELS_JS.replace(
      "const CHILD_ID = 'comp-b';",
      "const CHILD_ID = 'comp-b';\nconst GONE_ID = 'comp-gone';",
    )
      .replace("import Child from './child/Child.svelte';", "import Child from './child/Child.svelte';\nimport Gone from './gone/Gone.svelte';")
      .replace('  [CHILD_ID]: Child,', '  [CHILD_ID]: Child,\n  [GONE_ID]: Gone,'),
    'internal/store/schema.sql':
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-a', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-b', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-gone', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n",
  })
  assert.equal(r.status, 1)
  const lines = sectionLines(r.stdout, '== 7.', '== 8.')
  assert.equal(lines.length, 1)
  assert.match(lines[0], /registered builtin comp-gone has no component file/)
  assert.match(r.stderr, /section 7: 1/)
})

// Q2: the Component Builder can place any registered builtin, so a registered
// id with no shipped mount is placed-by-a-user-away — a note, never a finding.
test('a registered builtin with no shipped mount site is a note, not a finding', () => {
  const r = runScanCheckout({
    ...MOUNTED,
    'frontend/src/lib/builtins/panels.js': PANELS_JS.replace(
      "const CHILD_ID = 'comp-b';",
      "const CHILD_ID = 'comp-b';\nconst EXTRA_ID = 'comp-extra';",
    )
      .replace("import Child from './child/Child.svelte';", "import Child from './child/Child.svelte';\nimport Extra from './extra/Extra.svelte';")
      .replace('  [CHILD_ID]: Child,', '  [CHILD_ID]: Child,\n  [EXTRA_ID]: Extra,'),
    'frontend/src/lib/builtins/extra/Extra.svelte': '<p>extra</p>\n',
    'internal/store/schema.sql':
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-a', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-b', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-extra', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n",
  })
  assert.equal(r.status, 0)
  assert.deepEqual(sectionLines(r.stdout, '== 7.', '== 8.'), [])
  assert.match(r.stderr, /registered builtin comp-extra .*has no shipped mount site/)
  assert.match(r.stderr, /placement counts as a reference/)
})

// Parity runs in both directions: an id with no seed row and a seed row with
// no registry entry are each a finding.
test('a registry/seed mismatch is reported in both directions', () => {
  const r = runScanCheckout({
    ...MOUNTED,
    'internal/store/schema.sql':
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('comp-a', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n" +
      "INSERT OR IGNORE INTO components (name, source, origin, created_at, updated_at) VALUES ('ghost-panel', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);\n",
  })
  assert.equal(r.status, 1)
  const lines = sectionLines(r.stdout, '== 8.')
  assert.equal(lines.length, 2)
  assert.match(lines[0], /registered builtin comp-b has no components seed row/)
  assert.match(lines[1], /components seed ghost-panel has no registry entry/)
  assert.match(r.stderr, /section 8: 2/)
})

// The section-4 precedent: without the registry and the seed to read, the
// claim cannot be made, so both sections are a note — unchecked, never dead.
test('a checkout with no registry and no seed degrades to notes, never findings', () => {
  const r = runScanCheckout({ 'frontend/src/main.js': 'console.log(1)\n' })
  assert.equal(r.status, 0)
  assert.deepEqual(sectionLines(r.stdout, '== 7.'), [])
  assert.deepEqual(sectionLines(r.stdout, '== 8.'), [])
  assert.match(r.stderr, /builtins\/panels\.js is absent/)
  assert.match(r.stderr, /internal\/store\/schema\.sql is absent/)
  assert.match(r.stderr, /unchecked, never dead/)
})
