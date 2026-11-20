// Writes expected.jsonl.gz (one {"cut","tok"} a line, matching inputs.jsonl)
// and log.json from jieba-wasm and electron/tokenizer.ts. Run from the repo
// root after `pnpm install`:
//   node --experimental-strip-types server-go/internal/jieba/testdata/gen.mjs
import { readFileSync, writeFileSync } from 'node:fs';
import { gunzipSync, gzipSync } from 'node:zlib';
import { cut } from 'jieba-wasm';
import { tokenizeForIndex } from '../../../../electron/tokenizer.ts';

const dir = new URL('.', import.meta.url);
const pkg = new URL('../../../../node_modules/jieba-wasm/', dir);
const version = JSON.parse(readFileSync(new URL('package.json', pkg), 'utf8')).version;
const inputs = readFileSync(new URL('inputs.jsonl', dir), 'utf8').split('\n').filter((l) => l !== '').map((l) => JSON.parse(l));
const out = inputs.map((s) => JSON.stringify({ cut: cut(s, true), tok: tokenizeForIndex(s) })).join('\n') + '\n';
writeFileSync(new URL('expected.jsonl.gz', dir), gzipSync(Buffer.from(out), { level: 9 }));

// ln of every frequency in the dict and of its total, as float64 bits, from
// the wasm's own log: jieba-rs's f64::ln is compiler-builtins' libm there
// (musl's log.c), which differs from V8's Math.log in the last bit for some
// inputs. The function is found by its fdlibm coefficients and exported.
const xlog = wasmLog(readFileSync(new URL('pkg/nodejs/jieba_rs_wasm_bg.wasm', pkg)));
const dict = gunzipSync(readFileSync(new URL('../data/dict.txt.gz', dir))).toString('utf8');
const freq = new Map();
for (const line of dict.split('\n')) {
    const [w, f] = line.trim().split(/\s+/);
    if (w) freq.set(w, Number(f ?? 0));
}
let total = 0;
for (const f of freq.values()) total += f;
const bits = (x) => {
    const v = new DataView(new ArrayBuffer(8));
    v.setFloat64(0, x);
    return v.getBigUint64(0).toString(16);
};
const logs = {};
for (const f of [...new Set(freq.values()), total, 1]) logs[f] = bits(xlog(f));
writeFileSync(new URL('log.json', dir), JSON.stringify({ jiebaWasm: version, total, logs }) + '\n');
console.log(`jieba-wasm ${version}: ${inputs.length} lines, total ${total}`);

function wasmLog(b) {
    let p = 8;
    const leb = () => {
        let r = 0, s = 0, x;
        do {
            x = b[p++];
            r += (x & 0x7f) * 2 ** s;
            s += 7;
        } while (x >= 0x80);
        return r;
    };
    const enc = (n) => {
        const r = [];
        do {
            let x = n & 0x7f;
            n = Math.floor(n / 128);
            r.push(n ? x | 0x80 : x);
        } while (n);
        return r;
    };
    const f64 = (x) => {
        const a = new Uint8Array(9);
        a[0] = 0x44;
        new DataView(a.buffer).setFloat64(1, x, true);
        return Buffer.from(a);
    };
    const lg1 = f64(6.66666666666673513e-1), lg7 = f64(1.479819860511658591e-1);
    const secs = [];
    let nimp = 0, types = [], funcs = [], target = -1;
    while (p < b.length) {
        const id = b[p++], size = leb(), start = p;
        secs.push([id, start, start + size]);
        if (id === 1) {
            for (let n = leb(); n--; ) {
                p++;
                const ps = [...b.subarray(p + 1, p + 1 + b[p])];
                p += ps.length + 1;
                const nr = leb();
                types.push(ps.join() === '124' && nr === 1 && b[p] === 124);
                p += nr;
            }
        } else if (id === 2) {
            for (let n = leb(); n--; ) {
                for (let k = 0; k < 2; k++) {
                    const l = leb();
                    p += l;
                }
                if (b[p++] !== 0) throw new Error('import kind');
                leb();
                nimp++;
            }
        } else if (id === 3) {
            for (let n = leb(); n--; ) funcs.push(leb());
        } else if (id === 10) {
            for (let i = 0, n = leb(); i < n; i++) {
                const sz = leb(), body = b.subarray(p, p + sz);
                if (body.includes(lg1) && body.includes(lg7) && types[funcs[i]]) {
                    if (target >= 0) throw new Error('two log functions');
                    target = nimp + i;
                }
                p += sz;
            }
        }
        p = start + size;
    }
    if (target < 0) throw new Error('no log function');
    const parts = [b.subarray(0, 8)];
    for (const [id, s, e] of secs) {
        if (id !== 7) {
            parts.push(Buffer.from([id, ...enc(e - s)]), b.subarray(s, e));
            continue;
        }
        p = s;
        const n = leb();
        const body = Buffer.concat([Buffer.from(enc(n + 1)), b.subarray(p, e), Buffer.from([4, ...Buffer.from('xlog'), 0, ...enc(target)])]);
        parts.push(Buffer.from([7, ...enc(body.length)]), body);
    }
    const mod = new WebAssembly.Module(Buffer.concat(parts));
    const imports = {};
    for (const i of WebAssembly.Module.imports(mod)) (imports[i.module] ??= {})[i.name] = () => { throw new Error(i.name); };
    return new WebAssembly.Instance(mod, imports).exports.xlog;
}
