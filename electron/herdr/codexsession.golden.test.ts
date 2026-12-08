/**
 * The differential golden for G61's Go port of codex-session.ts's reads and
 * parsers (server-go/internal/herdrtranscript/codexsession.go): every case
 * in testdata/codexsession-cases.json run through the TypeScript, one JSON
 * line each. `HERDR_GOLDEN_UPDATE=1` writes codexsession-golden.jsonl;
 * otherwise the output must equal it. The Go test (TestCodexSessionGolden)
 * compares its own output to the same file, byte for byte.
 */
import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import {
    codexHomes,
    codexThreadsIn,
    isSideThread,
    noteCodexHomes,
    parseCodexCommand,
    parseCodexDaemon,
    parseCodexPs,
    parseFirstAsk,
    parseLsofRollouts,
    parseRolloutMeta,
    readFirstAsk,
    readMeta,
    registryThread,
    type CodexProcess,
} from './codex-session';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'codexsession-golden.jsonl');

type Case = Record<string, any>;

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

function run(c: Case, dir: string): unknown {
    for (const [rel, text] of Object.entries((c.files ?? {}) as Record<string, string>)) {
        const p = path.join(dir, rel);
        fs.mkdirSync(path.dirname(p), { recursive: true });
        fs.writeFileSync(p, text);
    }
    for (const [rel, stmts] of Object.entries((c.sql ?? {}) as Record<string, string[]>)) {
        const p = path.join(dir, rel);
        fs.mkdirSync(path.dirname(p), { recursive: true });
        const db = new Database(p);
        for (const s of stmts) db.exec(s);
        db.close();
    }
    switch (c.kind) {
        case 'meta':
            return c.texts.map((t: string) => parseRolloutMeta(t));
        case 'firstAsk':
            return c.texts.map((t: string) => parseFirstAsk(t));
        case 'command':
            return c.texts.map((t: string) => [parseCodexCommand(t), parseCodexDaemon(t)]);
        case 'ps': {
            const was = process.env.TZ;
            process.env.TZ = c.tz;
            try {
                return parseCodexPs(c.text, new Map(Object.entries(c.rollouts as Record<string, string>)));
            } finally {
                if (was === undefined) delete process.env.TZ;
                else process.env.TZ = was;
            }
        }
        case 'lsof': {
            const m = parseLsofRollouts(c.text);
            return Object.fromEntries([...m.keys()].sort().map(k => [k, m.get(k)]));
        }
        case 'read':
            return c.read.map((rel: string) => [readMeta(path.join(dir, rel)), readFirstAsk(path.join(dir, rel))]);
        case 'registry':
            return codexThreadsIn(c.homes.map((h: string) => path.join(dir, h)));
        case 'rows':
            return c.rows.map((r: Parameters<typeof registryThread>[0]) => registryThread(r));
        case 'side':
            return c.pairs.map(([s, t]: [unknown, unknown]) => isSideThread(s, t));
        case 'notes':
            return c.notes.map((procs: CodexProcess[]) => {
                noteCodexHomes(procs);
                return codexHomes(os.homedir(), {});
            });
    }
    throw new Error('unknown kind ' + c.kind);
}

describe('codex-session reads and parsers golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'codexsession-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'codexsession-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = run(fill(c, dir), dir);
            const esc = (s: string) => JSON.stringify(s).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out })
                .split(esc(dir))
                .join('@DIR@')
                .split(esc(os.homedir()))
                .join('@HOME@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
