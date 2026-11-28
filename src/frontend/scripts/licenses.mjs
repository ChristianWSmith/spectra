#!/usr/bin/env node
// Collects the license texts of every frontend package that ships in the
// bundle into one file, public/THIRD_PARTY_LICENSES.txt. Vite copies public/
// into dist/, and dist/ is embedded into the binary (main.go //go:embed).
//
// "Ships in the bundle" is computed from the installed node_modules tree:
// the transitive closure of package.json dependencies (Vite bundles them),
// plus svelte, a devDependency whose runtime is compiled into the bundle and
// whose compiler is emitted as a chunk. Other devDependencies (vite, jsdom,
// prettier, ...) do not ship and are left out.
//
// Each package must have a license identifier and at least one LICENSE or
// COPYING file at its root (or in a licenses/ directory). NOTICE files are
// included when present. Any package without them fails the run and is listed;
// no partial file is written. Output is deterministic, so re-running is a no-op.
//
// Usage: node scripts/licenses.mjs   (from src/frontend, or via the Taskfile)

import {
  existsSync,
  readFileSync,
  readdirSync,
  statSync,
  unlinkSync,
  writeFileSync,
  mkdirSync,
} from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const frontend = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const outFile = join(frontend, "public", "THIRD_PARTY_LICENSES.txt");

const rootPkg = JSON.parse(readFileSync(join(frontend, "package.json"), "utf8"));
const rootNames = [...Object.keys(rootPkg.dependencies ?? {}), "svelte"];

// Node-style resolution: walk up from the requesting package's directory.
function resolveDir(fromDir, name) {
  let dir = fromDir;
  for (;;) {
    const candidate = join(dir, "node_modules", name);
    if (existsSync(join(candidate, "package.json"))) return candidate;
    const parent = dirname(dir);
    if (parent === dir) return null;
    dir = parent;
  }
}

// Walk the dependency closure over what is actually installed.
const found = new Map(); // dir -> { name, dir, pkg }
const missing = [];
const queue = rootNames.map((name) => ({ name, from: frontend, optional: false, via: "(root)" }));
while (queue.length > 0) {
  const { name, from, optional, via } = queue.shift();
  const dir = resolveDir(from, name);
  if (dir === null) {
    if (!optional) missing.push(`${name} (required by ${via})`);
    continue;
  }
  if (found.has(dir)) continue;
  const pkg = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
  found.set(dir, { name: pkg.name ?? name, dir, pkg });
  for (const dep of Object.keys(pkg.dependencies ?? {})) {
    queue.push({ name: dep, from: dir, optional: false, via: pkg.name });
  }
  for (const dep of Object.keys(pkg.optionalDependencies ?? {})) {
    queue.push({ name: dep, from: dir, optional: true, via: pkg.name });
  }
}

if (missing.length > 0) {
  console.error(`error: ${missing.length} required package(s) are not installed; run npm install:`);
  for (const m of missing) console.error(`  - ${m}`);
  process.exit(1);
}

const LICENSE_FILE = /^(LICEN[CS]E|COPYING)/i;
const NOTICE_FILE = /^NOTICE/i;

function licenseIdentifier(pkg) {
  const normalize = (l) => (typeof l === "string" ? l : l?.type ?? null);
  if (Array.isArray(pkg.licenses)) {
    const ids = pkg.licenses.map(normalize).filter(Boolean);
    return ids.length ? ids.join(" OR ") : null;
  }
  return normalize(pkg.license) || null;
}

// Returns [{ rel, text }] for every license/notice file of one package.
function licenseFiles(dir) {
  const out = [];
  const take = (absDir, relPrefix) => {
    for (const entry of readdirSync(absDir).sort()) {
      const abs = join(absDir, entry);
      if (!statSync(abs).isFile()) continue;
      if (LICENSE_FILE.test(entry) || NOTICE_FILE.test(entry)) {
        out.push({ rel: relPrefix + entry, text: readFileSync(abs, "utf8") });
      }
    }
  };
  take(dir, "");
  for (const entry of readdirSync(dir).sort()) {
    const abs = join(dir, entry);
    if (/^licen[cs]es$/i.test(entry) && statSync(abs).isDirectory()) {
      take(abs, `${entry}/`);
    }
  }
  return out;
}

// Owner-approved overrides: these packages declare "license": "MIT" but ship no
// LICENSE file. The standard MIT text is generated here, with the copyright
// holder taken from the package's own package.json "author" (or the first
// "contributors" entry). Keyed by exact name@version so a new release cannot
// inherit an override silently.
const MIT_OVERRIDES = new Set(["@wailsio/runtime@3.0.0", "is-reference@3.0.3", "locate-character@3.0.0"]);
const GENERATED_NOTE = "license text generated from package.json metadata (no LICENSE file in package)";

function holderOf(pkg) {
  const person = (p) => (typeof p === "string" ? p : p?.name);
  const holder = person(pkg.author) ?? person(Array.isArray(pkg.contributors) ? pkg.contributors[0] : null);
  return holder ?? null;
}

function mitText(holder) {
  return [
    `Copyright (c) ${holder}`,
    "",
    "Permission is hereby granted, free of charge, to any person obtaining a copy",
    'of this software and associated documentation files (the "Software"), to deal',
    "in the Software without restriction, including without limitation the rights",
    "to use, copy, modify, merge, publish, distribute, sublicense, and/or sell",
    "copies of the Software, and to permit persons to whom the Software is",
    "furnished to do so, subject to the following conditions:",
    "",
    "The above copyright notice and this permission notice shall be included in all",
    "copies or substantial portions of the Software.",
    "",
    'THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR',
    "IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,",
    "FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE",
    "AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER",
    "LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,",
    "OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE",
    "SOFTWARE.",
  ].join("\n");
}

const packages = [...found.values()].map((p) => {
  const version = p.pkg.version ?? "unknown";
  const files = licenseFiles(p.dir);
  let generated = false;
  const hasOwnLicense = files.some((f) => LICENSE_FILE.test(f.rel.split("/").pop()));
  if (!hasOwnLicense && MIT_OVERRIDES.has(`${p.name}@${version}`) && licenseIdentifier(p.pkg) === "MIT") {
    const holder = holderOf(p.pkg);
    if (holder) {
      files.push({ rel: "LICENSE (generated)", text: mitText(holder), generated: true });
      generated = true;
    }
  }
  return {
    name: p.name,
    version,
    license: licenseIdentifier(p.pkg),
    files,
    generated,
    hasLicenseFile: hasOwnLicense || generated,
  };
});
packages.sort((a, b) => (a.name === b.name ? (a.version < b.version ? -1 : 1) : a.name < b.name ? -1 : 1));

const offenders = packages.filter((p) => !p.license || !p.hasLicenseFile);
if (offenders.length > 0) {
  console.error(`error: ${offenders.length} bundled package(s) have no license file or license identifier:`);
  for (const p of offenders) {
    const why = [!p.license && "no license identifier", !p.hasLicenseFile && "no LICENSE/COPYING file"]
      .filter(Boolean)
      .join(", ");
    console.error(`  - ${p.name}@${p.version}: ${why}`);
  }
  // Do not leave a stale bundle behind that would look complete.
  if (existsSync(outFile)) unlinkSync(outFile);
  process.exit(1);
}

const clean = (s) => s.replace(/\r\n?/g, "\n").replace(/\s+$/, "");
const rule = "=".repeat(72);
const lines = [];
lines.push("THIRD-PARTY LICENSES");
lines.push("Spectra frontend bundle. Generated by src/frontend/scripts/licenses.mjs");
lines.push("from package-lock.json and the installed node_modules tree.");
lines.push(`Packages: ${packages.length}`);
lines.push("");
lines.push("Summary");
for (const p of packages) lines.push(`  ${p.name}@${p.version}  ${p.license}`);
for (const p of packages) {
  lines.push("", rule, `${p.name}@${p.version}`, `License: ${p.license}`);
  if (p.generated) lines.push(`Note: ${GENERATED_NOTE}`);
  lines.push(rule);
  for (const f of p.files) {
    lines.push("", `----- ${f.rel} -----`, clean(f.text));
  }
}
lines.push("");

mkdirSync(dirname(outFile), { recursive: true });
const content = lines.join("\n");
if (!existsSync(outFile) || readFileSync(outFile, "utf8") !== content) {
  writeFileSync(outFile, content);
}

const withNotice = packages.filter((p) => p.files.some((f) => NOTICE_FILE.test(f.rel.split("/").pop())));
console.log(`wrote ${outFile}`);
console.log(`packages: ${packages.length}; with NOTICE: ${withNotice.map((p) => p.name).join(", ") || "none"}`);
