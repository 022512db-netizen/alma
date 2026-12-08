/**
 * The differential golden for G66's Go port of grok-history.ts
 * (server-go/internal/herdrtranscript/grokhistory.go, and Node's
 * path.win32.normalize in server-go/internal/nodepath): every case in
 * testdata/grokhistory-cases.json is a run of steps (files written, calls,
 * copies), run through the TypeScript, one JSON line each.
 * `HERDR_GOLDEN_UPDATE=1` writes grokhistory-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestGrokHistoryGolden) compares its own
 * output to the same file.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { grokHistoryCopy, grokHome, grokLines, grokSameDir, grokSessionDir, grokSessionFor, grokSessionIn, grokSessionsDir, grokTool, grokUserText } from './grok-history';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'grokhistory-golden.jsonl');

type Case = { name: string; steps: Record<string, any>[] };

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

/** A file's text: `parts` is [text, times] pairs, else `text`. */
function textOf(v: { text?: string; parts?: [string, number][] }): string {
    return v.parts ? v.parts.map(([s, n]) => s.repeat(n)).join('') : (v.text ?? '');
}

function touch(p: string, mtime: number | undefined): void {
    if (mtime !== undefined) fs.utimesSync(p, mtime / 1000, mtime / 1000);
}

function run(c: Case, dir: string): unknown[] {
    const out: unknown[] = [];
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'write': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                fs.writeFileSync(p, textOf(v));
                touch(p, v.mtime);
                break;
            }
            case 'append': {
                const p = path.join(dir, v.path);
                fs.appendFileSync(p, textOf(v));
                touch(p, v.mtime);
                break;
            }
            case 'mkdir':
                fs.mkdirSync(path.join(dir, v.path), { recursive: true });
                touch(path.join(dir, v.path), v.mtime);
                break;
            case 'touch':
                touch(path.join(dir, v.path), v.mtime);
                break;
            case 'rm':
                fs.rmSync(path.join(dir, v), { recursive: true, force: true });
                break;
            case 'home':
                out.push(grokHome((v.env === undefined ? {} : { GROK_HOME: v.env }) as NodeJS.ProcessEnv, v.home));
                break;
            case 'sessionsDir':
                out.push(grokSessionsDir(v));
                break;
            case 'tool':
                out.push(grokTool(v.name, v.args));
                break;
            case 'userText':
                out.push(grokUserText(v));
                break;
            case 'lines':
                out.push(grokLines(v));
                break;
            case 'normalize':
                out.push((v as string[]).map(p => path.win32.normalize(p)));
                break;
            case 'sameDir':
                out.push(grokSameDir(v[0], v[1], v[2]));
                break;
            case 'sessionDir':
                out.push(grokSessionDir(v.id, v.sessions));
                break;
            case 'sessionIn':
                out.push(grokSessionIn(v.cwd, v.since, v.sessions, v.platform));
                break;
            case 'sessionFor':
                out.push(grokSessionFor(v.cwd, v.since, v.sessions, v.now));
                break;
            case 'copy':
                out.push(grokHistoryCopy(v.id, v.sessions, v.dir));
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
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('grok-history golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'grokhistory-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'grokhistory-')));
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
