/**
 * The differential golden for sleep.ts (server-go/internal/herdr/sleep.go):
 * every case in testdata/sleep-cases.json run step by step, on a clock the
 * case sets, in a temp folder that holds the shared files. Several
 * HerdrSleep instances on one file stand for several Alma servers on one
 * herdr. `HERDR_GOLDEN_UPDATE=1` writes sleep-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestSleepGolden) compares its own
 * output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import { AgentExits, backgroundWork, claimSweep, followKeepsAwake, herdrSharedDir, HerdrSleep, parsePs, pickSleepable, pidAlive, sideFolderMtime, sleepLimit, wakeTarget } from './sleep';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'sleep-golden.jsonl');

type Json = any;

/** Every file under dir (a .tmp left would show), by its path in it. */
function filesOf(dir: string): Record<string, string> {
    const out: Record<string, string> = {};
    const walk = (d: string) => {
        for (const e of fs.readdirSync(d, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))) {
            const p = path.join(d, e.name);
            if (e.isDirectory()) walk(p);
            else out[path.relative(dir, p).split(path.sep).join('/')] = fs.readFileSync(p, 'utf8');
        }
    };
    walk(dir);
    return out;
}

/** Writes whole and renames, as another server would. */
function put(file: string, text: string): void {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file + '.w', text);
    fs.renameSync(file + '.w', file);
}

const nul = <T,>(v: T | undefined): T | null => (v === undefined ? null : v);

function runCase(c: Json, dir: string): unknown {
    let clock = 1_000_000_000_000;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => clock);
    const at = (rel: string) => path.join(dir, rel);
    try {
        switch (c.op) {
            case 'sleep': {
                for (const [n, t] of Object.entries((c.files ?? {}) as Record<string, string>)) put(at(n), t);
                const inst: Record<string, HerdrSleep> = {};
                const out: unknown[] = [];
                for (const st of c.steps) {
                    if (st.now !== undefined) {
                        clock = st.now;
                        continue;
                    }
                    if (st.new) {
                        inst[st.new] = new HerdrSleep(st.file ? at(st.file) : null, (st.legacy ?? []).map((l: string) => at(l)));
                        out.push({ new: st.new });
                    } else if (st.write) {
                        put(at(st.write[0]), st.write[1]);
                        out.push({ wrote: st.write[0] });
                    } else if (st.get) out.push({ get: nul(inst[st.get[0]].get(st.get[1])) });
                    else if (st.has) out.push({ has: inst[st.has[0]].has(st.has[1]) });
                    else if (st.list) out.push({ list: inst[st.list].list() });
                    else if (st.add) {
                        inst[st.add[0]].add(JSON.parse(JSON.stringify(st.add[1])));
                        out.push({ added: st.add[1].pane_id });
                    } else if (st.mark) {
                        inst[st.mark[0]].markAsleep(st.mark[1]);
                        out.push({ marked: st.mark[1] });
                    } else if (st.remove) out.push({ removed: inst[st.remove[0]].remove(st.remove[1]) });
                    else if (st.wake) {
                        if (st.wake[2] === undefined) inst[st.wake[0]].wake(st.wake[1]);
                        else inst[st.wake[0]].wake(st.wake[1], st.wake[2]);
                        out.push({ woke: st.wake[1] });
                    } else if (st.carry) {
                        const [i, id, pane, trust, t] = st.carry;
                        out.push({ carry: inst[i].carry(id, pane, trust, ...(t === undefined ? [] : [t])) });
                    } else if (st.prune) out.push({ pruned: inst[st.prune[0]].prune(new Set(st.prune[1])) });
                    else if (st.overlay) out.push({ overlay: inst[st.overlay[0]].overlay(st.overlay[1], st.overlay[2]) });
                    else throw new Error('unknown step ' + JSON.stringify(st));
                }
                return { out, files: filesOf(dir) };
            }
            case 'pick': {
                const calls: unknown[] = [];
                const r = pickSleepable(c.snapshot, {
                    idleMs: c.idleMs,
                    ...(c.idleOf
                        ? {
                              idleMsOf: p => {
                                  calls.push(['idleOf', p.pane_id]);
                                  return c.idleOf[p.pane_id] ?? null;
                              },
                          }
                        : {}),
                    now: c.now,
                    perSweep: c.perSweep,
                    lastActive: p => {
                        calls.push(['last', p.pane_id]);
                        return c.last[p.pane_id] ?? null;
                    },
                    keep: p => {
                        calls.push(['keep', p.pane_id]);
                        return (c.keep ?? []).includes(p.pane_id);
                    },
                });
                return { r, calls };
            }
            case 'limit':
                return { r: sleepLimit(c.id, { sleepMs: c.sleepMs, reapMs: c.reapMs, spawned: new Set(c.spawned), followed: id => c.followed.includes(id) }) };
            case 'follow':
                return { r: followKeepsAwake(c.w ?? undefined, c.now) };
            case 'wake':
                return { r: wakeTarget(c.method, c.params) };
            case 'side': {
                for (const d of c.dirs ?? []) fs.mkdirSync(at(d), { recursive: true });
                for (const f of c.files ?? []) {
                    fs.mkdirSync(path.dirname(at(f.p)), { recursive: true });
                    fs.writeFileSync(at(f.p), 'x');
                    fs.utimesSync(at(f.p), f.mtime, f.mtime);
                }
                return { r: c.depth === undefined ? sideFolderMtime(at(c.transcript)) : sideFolderMtime(at(c.transcript), c.depth) };
            }
            case 'ps':
                return { r: parsePs(c.out) };
            case 'bg':
                return { r: c.grace === undefined ? backgroundWork(parsePs(c.out), c.foreground) : backgroundWork(parsePs(c.out), c.foreground, c.grace) };
            case 'shared':
                return { r: herdrSharedDir(c.home) };
            case 'claim': {
                const file = at('state/sweep.json');
                if (c.file !== undefined) put(file, c.file);
                const calls: number[] = [];
                const r = claimSweep(file, c.self, c.now, pid => {
                    calls.push(pid);
                    return (c.alive ?? []).includes(pid);
                });
                return { r, calls, files: filesOf(dir) };
            }
            case 'alive':
                return { r: c.pids.map((p: number | string) => pidAlive(p === '$self' ? process.pid : (p as number))) };
            case 'exits': {
                const file = c.noFile ? null : at('state/agents.json');
                if (c.file !== undefined) put(at('state/agents.json'), c.file);
                let x = new AgentExits(file);
                const out: unknown[] = [];
                for (const st of c.steps) {
                    if (st.reload) {
                        x = new AgentExits(file);
                        out.push({ reloaded: true });
                    } else if (st.observe) {
                        const [panes, t, skip, term] = st.observe;
                        const calls: unknown[] = [];
                        const r = x.observe(
                            panes,
                            t,
                            id => {
                                calls.push(['skip', id]);
                                return (skip ?? []).includes(id);
                            },
                            ...(term === undefined
                                ? []
                                : [
                                      (id: string) => {
                                          calls.push(['term', id]);
                                          return term.includes(id);
                                      },
                                  ])
                        );
                        out.push({ exited: r.exited, needLaunch: r.needLaunch, calls });
                    } else if (st.launch) {
                        x.setLaunch(st.launch[0], st.launch[1], { flags: st.launch[2], cwd: st.launch[3] });
                        out.push({ launched: st.launch[0] });
                    } else if (st.get) out.push({ get: nul(x.get(st.get)) });
                    else throw new Error('unknown step ' + JSON.stringify(st));
                }
                return { out, files: filesOf(dir) };
            }
        }
        throw new Error('unknown op ' + c.op);
    } finally {
        now.mockRestore();
    }
}

describe.skipIf(process.platform === 'win32')('sleep golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'sleep-cases.json'), 'utf8')) as { cases: Json[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'sleep-golden-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = runCase(c, dir);
            const esc = JSON.stringify(dir).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc).join('@DIR@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
