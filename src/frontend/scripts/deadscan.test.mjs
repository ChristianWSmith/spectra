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

test('a CSS class that no source and no dependency names is reported under section 4', () => {
  const r = runScan({
    'public/app.css': '.lonely-class { color: red }\n',
    'node_modules/fake-pkg/dist/index.js': "export const x = 'unrelated'\n",
  })
  assert.match(CSS_SECTION(r.stdout), /public\/app\.css: \.lonely-class/)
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

test('the failure message states the no-exception-lists rule', () => {
  const r = runScan({ 'public/app.css': '.lonely-class { color: red }\n' })
  assert.match(r.stderr, /Never add an exception list or an allowlist entry/)
  assert.match(r.stderr, /A flagged item is a candidate, not a verdict/)
})
