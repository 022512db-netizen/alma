/**
 * The differential golden for G68's Go port of agy-history.ts
 * (server-go/internal/herdrtranscript/agyhistory.go): every case in
 * testdata/agyhistory-cases.json is a run of steps (protobuf payloads,
 * databases written with SQL, files, copies), run through the TypeScript,
 * one JSON line each. `HERDR_GOLDEN_UPDATE=1` writes agyhistory-golden.jsonl;
 * otherwise the output must equal it. The Go test (TestAgyHistoryGolden)
 * compares its own output to the same file.
 */
import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { agyCopiesDir, agyDbOf, agyHistoryCopy, agyHistoryLines, agyHistoryStep, isAgyHistoryCopy, pbFields } from './agy-history';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'agyhistory-golden.jsonl');

type Case = { name: string; steps: Record<string, any>[] };

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

/** Every file and folder under dir, sorted, folders with a trailing slash. */
function list(dir: string, rel = ''): string[] {
    let names: string[];
    try {
        names = fs.readdirSync(dir).sort();
    } catch {
        return [];
    }
    const out: string[] = [];
    for (const n of names) {
        const p = path.join(dir, n);
        if (fs.lstatSync(p).isDirectory()) {
            out.push(rel + n + '/');
            out.push(...list(p, rel + n + '/'));
        } else out.push(rel + n);
    }
    return out;
}

function run(c: Case, dir: string): unknown[] {
    const out: unknown[] = [];
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'sql': {
                const p = path.join(dir, v.db);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                const conn = new Database(p);
                conn.exec(v.exec);
                conn.close();
                break;
            }
            case 'write': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                fs.writeFileSync(p, v.text);
                break;
            }
            case 'touch': {
                const at = new Date(v.mtime);
                fs.utimesSync(path.join(dir, v.path), at, at);
                break;
            }
            case 'mkdir':
                fs.mkdirSync(path.join(dir, v), { recursive: true });
                break;
            case 'cat': {
                let text: string | null = null;
                try {
                    text = fs.readFileSync(path.join(dir, v), 'utf8');
                } catch {
                    /* none */
                }
                out.push(text);
                break;
            }
            case 'ls':
                out.push(list(path.join(dir, v)));
                break;
            case 'pb': {
                const m = pbFields(Buffer.from(v, 'hex'));
                out.push(m ? [...m].map(([f, vals]) => [f, vals.map(x => (Buffer.isBuffer(x) ? { hex: x.toString('hex') } : x))]) : null);
                break;
            }
            case 'step': {
                try {
                    out.push(agyHistoryStep(v.index, v.type, Buffer.from(v.hex, 'hex')));
                } catch {
                    out.push('throw');
                }
                break;
            }
            case 'dbOf':
                out.push(agyDbOf(v));
                break;
            case 'lines':
                out.push((v.before === undefined ? agyHistoryLines(v.db) : agyHistoryLines(v.db, v.before)).toString('utf8'));
                break;
            case 'copy':
                out.push(agyHistoryCopy(v.id, v.roots, v.dir));
                break;
            case 'isCopy':
                out.push(isAgyHistoryCopy(agyCopiesDir() + v));
                break;
            case 'isCopyAbs':
                out.push(isAgyHistoryCopy(v));
                break;
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('agy-history golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'agyhistory-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'agyhistory-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = run(fill(c, dir), dir);
            const esc = (s: string) => JSON.stringify(s).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc(dir)).join('@DIR@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
