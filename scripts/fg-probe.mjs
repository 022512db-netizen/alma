// Prints fast-glob's matches (sorted) for each pattern over a fixture tree; used to pin the Go glob.
import fg from 'fast-glob';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
const root = fs.mkdtempSync(path.join(os.tmpdir(), 'fg-'));
const files = ['a.ts', 'b.js', '.env', 'src/x.ts', 'src/y.tsx', 'src/.hidden/z.ts', 'src/deep/w.ts', 'lib/q.ts', 'lib/r.md', 'A.TS', 'odd name.txt', 'foo+bar@1.txt', 'x.min.js', 'src/deep/more/v.go'];
for (const f of files) { fs.mkdirSync(path.dirname(path.join(root, f)), { recursive: true }); fs.writeFileSync(path.join(root, f), 'x'); }
fs.mkdirSync(path.join(root, 'empty'));
fs.symlinkSync(path.join(root, 'src'), path.join(root, 'srclink'));
const pats = JSON.parse(process.argv[2]);
const out = {};
for (const p of pats) out[p] = (await fg(p, { cwd: root, dot: true, onlyFiles: false, followSymbolicLinks: false, unique: true, suppressErrors: true })).sort();
console.log(JSON.stringify(out, null, 1));
