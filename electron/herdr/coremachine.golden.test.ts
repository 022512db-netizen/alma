/**
 * The differential golden for G70's Go port of core-machine.ts
 * (server-go/internal/herdr/coremachine.go): every case in
 * testdata/coremachine-cases.json is a run of steps (addresses, the look
 * script, looks parsed, copies, a RemoteMachine refreshed and asked for
 * Codex threads, pi sessions and transcripts) against a fake machine whose
 * exec answers the way sh would, one JSON line each.
 * `HERDR_GOLDEN_UPDATE=1` writes coremachine-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestCoreMachineGolden) compares its own
 * output to the same file. Each case gets a fresh module and its own clock.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';

process.env.TZ = 'UTC';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coremachine-golden.jsonl');

type Case = { name: string; steps: Record<string, any>[] };
type Mod = typeof import('./core-machine');

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

const text = (v: string | string[]) => (Array.isArray(v) ? v.join('\n') : v);

/** A look as JSON: its Maps and Set as lists of entries. */
function lookJSON(l: ReturnType<Mod['parseLook']>) {
    return {
        skew: l.skew,
        home: l.home,
        codex: l.codex,
        files: [...l.files],
        claude: [...l.claude],
        realHome: l.realHome,
        tmp: l.tmp,
        piStarts: [...l.piStarts],
        piSessions: [...l.piSessions],
        piFiles: [...l.piFiles],
        agy: [...l.agy],
        agyPanes: [...l.agyPanes],
    };
}

async function run(m: Mod, c: Case, dir: string): Promise<unknown[]> {
    const out: unknown[] = [];
    let t = 0;
    const files = new Map<string, string>();
    let look = '';
    let answers: [string, { code?: number | null; text?: string; throw?: string }][] = [];
    const calls: string[] = [];
    // The fake machine: the case's answers first, then sh's.
    const exec: import('./core-machine').MachineExec = async (_machine, line) => {
        calls.push(line);
        const ok = (s: string | Buffer) => ({ code: 0, stdout: Buffer.isBuffer(s) ? s : Buffer.from(s) });
        const hit = answers.find(([sub]) => line.includes(sub));
        if (hit) {
            if (hit[1].throw) throw new Error(hit[1].throw);
            return { code: hit[1].code === undefined ? 0 : hit[1].code, stdout: Buffer.from(hit[1].text ?? '') };
        }
        if (line.includes('pgrep codex')) return ok(look);
        const head = /^head -n 1 '(.+)'$/.exec(line);
        if (head) {
            const f = files.get(head[1]);
            return f === undefined ? { code: 1, stdout: Buffer.alloc(0) } : ok(f.slice(0, f.indexOf('\n') + 1));
        }
        const copy = /^f='(.+?)'; .*tail -c \+(\d+) "\$f" \| head -c (\d+)$/.exec(line);
        if (copy) {
            const f = files.get(copy[1]);
            if (f === undefined) return { code: 3, stdout: Buffer.alloc(0) };
            const buf = Buffer.from(f);
            const from = Number(copy[2]) - 1;
            return ok(Buffer.concat([Buffer.from(`${buf.length}\n`), buf.subarray(from, from + Number(copy[3]))]));
        }
        return { code: 127, stdout: Buffer.alloc(0) };
    };
    let machine: InstanceType<Mod['RemoteMachine']> | null = null;
    const err = (e: unknown) => ({ error: (e as Error).message });
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'machineOf':
                out.push((v as string[]).map(a => m.machineOf(a)));
                break;
            case 'remoteAddress':
                out.push((v as [string, string][]).map(([a, b]) => m.remoteAddress(a, b)));
                break;
            case 'script':
                out.push(m.lookScript(v.claude ?? [], v.pi ?? [], !!v.agy));
                break;
            case 'parse': {
                const side = new Set<string>(v.side ?? []);
                out.push(lookJSON(m.parseLook(text(v.text), v.machine, v.localNow, f => side.has(f))));
                break;
            }
            case 'mirrorPath':
                out.push(m.mirrorPath(v[0], v[1], v[2]));
                break;
            case 'look':
                look = text(v);
                break;
            case 'files':
                for (const [f, s] of Object.entries(v as Record<string, string | null>)) {
                    if (s === null) files.delete(f);
                    else files.set(f, s);
                }
                break;
            case 'answers':
                answers = v;
                break;
            case 'write': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                fs.writeFileSync(p, v.text);
                break;
            }
            case 'read': {
                const p = path.join(dir, v);
                out.push(fs.existsSync(p) ? fs.readFileSync(p, 'utf8') : null);
                break;
            }
            case 'sync':
                try {
                    await m.syncCopy(exec, 'box', v.remote, path.join(dir, v.local));
                    out.push('ok');
                } catch (e) {
                    out.push(err(e));
                }
                break;
            case 'clock':
                t = v;
                break;
            case 'tick':
                t += v;
                break;
            case 'machine':
                machine = new m.RemoteMachine(v, exec, path.join(dir, 'mirror'), () => t);
                break;
            case 'refresh':
                await machine!.refresh(v.claude ?? [], v.pi ?? [], !!v.agy);
                out.push({ unreadable: machine!.unreadable, looked: machine!.looked, home: machine!.home });
                break;
            case 'codexFind':
                out.push(machine!.codex.find(v.panes, undefined, undefined, v.held ? new Set(v.held) : undefined));
                break;
            case 'piFind': {
                const held = v.held as Record<string, string> | undefined;
                out.push(machine!.piFind(v.panes, held ? (kind2, id) => held[`${kind2}:${id}`] : undefined));
                break;
            }
            case 'piSession':
                out.push(machine!.piSession(v[0], v[1] ?? undefined));
                break;
            case 'claudeSession':
                out.push(machine!.claudeSession(v));
                break;
            case 'agySession':
                out.push(machine!.agySession(v));
                break;
            case 'transcript':
                try {
                    out.push(await machine!.transcriptPath(v.agent, v.id, v.claudeDir));
                } catch (e) {
                    out.push(err(e));
                }
                break;
            case 'mirror':
                try {
                    const f = await machine!.mirror(v.agent, v.id, v.claudeDir);
                    out.push(f === null ? null : { file: f, text: fs.readFileSync(f, 'utf8') });
                } catch (e) {
                    out.push(err(e));
                }
                break;
            case 'calls':
                out.push(calls.splice(0).map(l => (l.includes('pgrep codex') ? 'LOOK' : l)));
                break;
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('core-machine golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coremachine-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'coremachine-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            vi.resetModules();
            const m = await import('./core-machine');
            const out = await run(m, fill(c, dir), dir);
            const esc = (s: string) => JSON.stringify(s).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc(dir)).join('@DIR@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const out = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, out);
        else expect(out).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
