/**
 * The differential golden for G67's Go port of opencode-history.ts
 * (server-go/internal/herdrtranscript/opencodehistory.go): every case in
 * testdata/opencodehistory-cases.json is a run of steps (databases written
 * with SQL, files, calls, copies), run through the TypeScript, one JSON
 * line each. `HERDR_GOLDEN_UPDATE=1` writes opencodehistory-golden.jsonl;
 * otherwise the output must equal it. The Go test
 * (TestOpencodeHistoryGolden) compares its own output to the same file.
 */
import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import {
    isOpencodeCopy,
    opencodeCopiesDir,
    opencodeDataDir,
    opencodeDb,
    opencodeHistoryCopy,
    opencodeLines,
    opencodeSessionFor,
    opencodeSessionIn,
    OpencodeTabStarts,
    opencodeTool,
    opencodeWinDir,
} from './opencode-history';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'opencodehistory-golden.jsonl');

type Case = { name: string; steps: Record<string, any>[] };

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

function run(c: Case, dir: string): unknown[] {
    const out: unknown[] = [];
    let tabs: OpencodeTabStarts | null = null;
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'sql': {
                const conn = new Database(path.join(dir, v.db));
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
            case 'mkdir':
                fs.mkdirSync(path.join(dir, v.path), { recursive: true });
                break;
            case 'rm':
                fs.rmSync(path.join(dir, v), { recursive: true, force: true });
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
            case 'tool':
                out.push(opencodeTool(v.name, v.args));
                break;
            case 'dataDir':
                out.push(opencodeDataDir((v.env === undefined ? {} : { XDG_DATA_HOME: v.env }) as NodeJS.ProcessEnv, v.home));
                break;
            case 'db':
                out.push(opencodeDb(v));
                break;
            case 'winDir':
                out.push(opencodeWinDir(v));
                break;
            case 'isCopy':
                out.push(isOpencodeCopy(opencodeCopiesDir() + v));
                break;
            case 'lines':
                out.push(opencodeLines(v.db, v.id));
                break;
            case 'copy':
                out.push(opencodeHistoryCopy(v.id, v.db, v.dir));
                break;
            case 'sessionIn':
                out.push(opencodeSessionIn(v.db, v.cwd, v.platform, v.since));
                break;
            case 'sessionFor':
                out.push(opencodeSessionFor(v.cwd, v.since, v.db));
                break;
            case 'tabs':
                tabs = new OpencodeTabStarts(v.born, v.settle, v.slack, v.kind);
                break;
            case 'since':
                out.push(tabs!.since(v.pane, v.agent, v.now));
                break;
            case 'sinceN':
                for (let i = 0; i < v.n; i++) tabs!.since(v.prefix + i, v.agent, v.now);
                break;
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('opencode-history golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'opencodehistory-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'opencodehistory-')));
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
