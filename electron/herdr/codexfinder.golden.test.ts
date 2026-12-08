/**
 * The differential golden for G62's Go port of codex-session.ts's
 * CodexSessionFinder (server-go/internal/herdrtranscript/codexfinder.go):
 * every case in testdata/codexfinder-cases.json is a run of steps (files
 * written, the clock moved, processes and registry changed, finds), run
 * through the TypeScript, one JSON line each. `HERDR_GOLDEN_UPDATE=1` writes
 * codexfinder-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestCodexFinderGolden) compares its own output to the same file.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import {
    CodexSessionFinder,
    forgetCodexPrompts,
    localRolloutFiles,
    noteCodexPrompt,
    parseCodexPs,
    parseLsofRollouts,
    readMeta,
    type CodexProcess,
    type CodexThread,
    type RolloutFiles,
} from './codex-session';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'codexfinder-golden.jsonl');

type Case = { name: string; tz: string; now: number; steps: Record<string, any>[] };

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

function run(c: Case, dir: string): unknown[] {
    let t = c.now;
    let procs: CodexProcess[] | 'throw' = [];
    let threads: CodexThread[] | null | 'throw' = null;
    let finder: CodexSessionFinder | null = null;
    const make = (o: { homes?: string[]; pending?: string[] } = {}) => {
        const pending = o.pending && new Set(o.pending.map(p => path.join(dir, p)));
        const files: RolloutFiles = pending
            ? { join: localRolloutFiles.join, list: localRolloutFiles.list, stat: localRolloutFiles.stat, meta: f => (pending.has(f) ? undefined : readMeta(f)) }
            : localRolloutFiles;
        const homes = (o.homes ?? ['.codex']).map(h => path.join(dir, h));
        return new CodexSessionFinder(
            dir,
            () => t,
            () => {
                if (procs === 'throw') throw new Error('ps');
                return procs;
            },
            () => {
                if (threads === 'throw') throw new Error('registry');
                return threads;
            },
            files,
            () => homes
        );
    };
    const out: unknown[] = [];
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'write':
            case 'append': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                if (kind === 'write') fs.writeFileSync(p, v.text);
                else fs.appendFileSync(p, v.text);
                fs.utimesSync(p, new Date(v.mtime), new Date(v.mtime));
                break;
            }
            case 'touch':
                fs.utimesSync(path.join(dir, v.path), new Date(v.mtime), new Date(v.mtime));
                break;
            case 'time':
                t = v;
                break;
            case 'procs':
                procs = v;
                break;
            case 'threads':
                threads = v;
                break;
            case 'ps':
                procs = parseCodexPs(v.text, parseLsofRollouts(v.lsof));
                break;
            case 'told':
                noteCodexPrompt(v.pane, v.text, v.at);
                break;
            case 'new':
                finder = make(v);
                break;
            case 'find': {
                finder ??= make();
                const allow = (ids?: string[]) => (ids ? (id: string) => ids.includes(id) : undefined);
                const found = finder.find(v.panes, allow(v.mayRename), allow(v.hooked), new Set(v.held ?? []));
                const why = Object.fromEntries(v.panes.map((p: { pane_id: string }) => [p.pane_id, finder!.explain(p.pane_id)]));
                out.push({ found, why });
                break;
            }
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('CodexSessionFinder golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'codexfinder-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'codexfinder-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const was = process.env.TZ;
            process.env.TZ = c.tz;
            forgetCodexPrompts();
            try {
                const out = run(fill(c, dir), dir);
                const esc = (s: string) => JSON.stringify(s).slice(1, -1);
                lines[i] = JSON.stringify({ name: c.name, out })
                    .split(esc(dir))
                    .join('@DIR@')
                    .split(esc(os.homedir()))
                    .join('@HOME@');
            } finally {
                forgetCodexPrompts();
                if (was === undefined) delete process.env.TZ;
                else process.env.TZ = was;
            }
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
