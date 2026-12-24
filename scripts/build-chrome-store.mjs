#!/usr/bin/env node
/* global process */
// The browser extension as the Chrome Web Store gets it:
//
//   node scripts/build-chrome-store.mjs [out]      (dist/chrome-store)
//
// writes out/extension, to load unpacked, and out/alma-browser-<version>.zip,
// to upload. It is electron/chrome-extension with what
// electron/chrome-extension-store has in place of its own: plain input
// (input.js for human.js), the store's build.js, and its description in more
// languages. The page by which one from before 2.0 brought itself up to date
// stays out. What the store's forms are filled with is in
// electron/chrome-extension-store/LISTING.md.

import { execFileSync } from 'node:child_process';
import { cpSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const out = path.resolve(process.argv[2] || path.join(root, 'dist/chrome-store'));
const dir = path.join(out, 'extension');
const store = path.join(root, 'electron/chrome-extension-store');

rmSync(dir, { recursive: true, force: true });
mkdirSync(out, { recursive: true });
const skip = new Set(['human.js', 'reload.html', 'reload.js', 'config.json', 'LISTING.md', '.DS_Store']);
const filter = p => !skip.has(path.basename(p));
cpSync(path.join(root, 'electron/chrome-extension'), dir, { recursive: true, filter });
cpSync(store, dir, { recursive: true, filter });

const edit = (file, fn) => {
    const p = path.join(dir, file);
    const was = readFileSync(p, 'utf8');
    const now = fn(was);
    if (now === was) throw new Error(`${file}: nothing to change for the store`);
    writeFileSync(p, now);
};
edit('keys.js', s => s.replace('./human.js', './input.js'));
edit('agent.js', s =>
    s
        .replace(/\/\/\n\/\/ This, cdp\.js, human\.js[^]*?\n\n/, '\n')
        .replace('import * as human from "./human.js"', 'import * as input from "./input.js"')
        .replace(/\bhuman\./g, 'input.')
);
edit('manifest.json', s => {
    const { manifest_version, ...m } = JSON.parse(s);
    return `${JSON.stringify({ manifest_version, default_locale: 'en', ...m, description: '__MSG_description__' }, null, 4)}\n`;
});

const files = readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter(e => e.isFile())
    .map(e => path.relative(dir, path.join(e.parentPath, e.name)))
    .sort();
for (const f of files) {
    if (/\.(js|html|json)$/.test(f) && /human/i.test(readFileSync(path.join(dir, f), 'utf8'))) throw new Error(`${f} still mentions human.js`);
}
const { version, key } = JSON.parse(readFileSync(path.join(dir, 'manifest.json'), 'utf8'));
if (key) throw new Error('the store gives the extension its key: the manifest must have none');
const zip = path.join(out, `alma-browser-${version}.zip`);
rmSync(zip, { force: true });
execFileSync('zip', ['-X', '-q', zip, ...files], { cwd: dir });
console.log(`${zip}\n${files.map(f => `  ${f}`).join('\n')}`);
