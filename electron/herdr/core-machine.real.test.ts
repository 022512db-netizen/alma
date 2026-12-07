import { spawn, spawnSync, type ChildProcess } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { RemoteMachine, mirrorPath, type MachineExec } from './core-machine';
import { ompSessionDirName } from './pi-session';

/**
 * The look and the copy run by a real sh against a real process list, as
 * they run on a machine hc reaches: macOS's ps -E and lsof, Linux's /proc.
 * The "machine" is this one, with HOME pointed at a folder of its own and a
 * process named codex that holds its rollout open, the way Codex does.
 */
const posix = process.platform === 'darwin' || process.platform === 'linux';
const tools = posix && ['pgrep', 'ps', 'find', 'stat'].every(t => spawnSync('sh', ['-c', `command -v ${t}`]).status === 0);

const SID = '019a5e2c-aaaa-7bbb-8ccc-9ddd0eee1fff';
const pad = (n: number) => String(n).padStart(2, '0');

describe.skipIf(!tools)('herdr-core machines, read by a real shell', () => {
    let dir: string;
    let home: string;
    let codex: ChildProcess | null = null;

    beforeEach(() => {
        // Not its real path: on macOS the temp folder is reached through a
        // symlink, and lsof names open files by the real one.
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-hc-real-'));
        home = path.join(dir, 'home');
    });
    afterEach(() => {
        codex?.kill('SIGKILL');
        codex = null;
        fs.rmSync(dir, { recursive: true, force: true });
    });

    const exec: MachineExec = (_machine, line) =>
        new Promise((resolve, reject) => {
            const child = spawn('sh', ['-c', line], { env: { ...process.env, HOME: home, CLAUDE_CONFIG_DIR: '' } });
            const out: Buffer[] = [];
            child.stdout.on('data', (b: Buffer) => out.push(b));
            child.on('error', reject);
            child.on('close', code => resolve({ code, stdout: Buffer.concat(out) }));
        });

    it("finds a running Codex's thread through its open rollout, and copies the transcript", async () => {
        const now = new Date();
        const day = path.join(home, '.codex', 'sessions', String(now.getFullYear()), pad(now.getMonth() + 1), pad(now.getDate()));
        fs.mkdirSync(day, { recursive: true });
        const rollout = path.join(day, `rollout-2026-11-09T10-00-00-${SID}.jsonl`);
        const meta = { type: 'session_meta', payload: { id: SID, cwd: home, timestamp: new Date(Date.now() - 2_000).toISOString(), originator: 'codex-tui' } };
        const reply = { type: 'response_item', payload: { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'hi' }] } };
        const body = `${JSON.stringify(meta)}\n${JSON.stringify(reply)}\n`;
        fs.writeFileSync(rollout, body);
        // A Claude's session file, as Claude Code keeps one per process.
        fs.mkdirSync(path.join(home, '.claude', 'sessions'), { recursive: true });
        fs.writeFileSync(path.join(home, '.claude', 'sessions', '4242.json'), JSON.stringify({ sessionId: 'abcdef12-3456', cwd: '/w' }, null, 2));

        // "codex": node under that name (macOS's ps -E shows no environment
        // for its own platform binaries, sleep included; it does for an
        // installed program like Codex), its rollout open on fd 3, in hc's
        // terminal t7.
        const bin = path.join(dir, 'bin', 'codex');
        fs.mkdirSync(path.dirname(bin));
        fs.symlinkSync(process.execPath, bin);
        codex = spawn('sh', ['-c', 'exec 3>>"$R"; exec "$B" -e "setTimeout(() => {}, 120000)"'], {
            env: { ...process.env, HOME: home, R: rollout, B: bin, HC_TERMINAL_ID: 't7' },
            stdio: 'ignore',
        });
        await new Promise(r => setTimeout(r, 600));

        let t = Date.now();
        const machine = new RemoteMachine('box', exec, path.join(dir, 'mirror'), () => t);
        await machine.refresh([4242]);
        expect(machine.unreadable).toBe(false);
        expect(machine.home).toBe(home);
        expect(machine.claudeSession(4242)).toEqual({ id: 'abcdef12-3456', cwd: '/w', dir: path.join(home, '.claude') });
        // The rollout's first line is read after the first look; the next look uses it.
        t += 6_000;
        await machine.refresh([4242]);
        expect(machine.codex.find([{ pane_id: 'box/t7', cwd: home, agent: 'codex', agent_session: null }])).toEqual([{ paneId: 'box/t7', sessionId: SID }]);

        const file = await machine.mirror('codex', SID);
        expect(file).toBe(mirrorPath(path.join(dir, 'mirror'), 'box', rollout));
        expect(fs.readFileSync(file!, 'utf8')).toBe(body);

        // Codex goes on writing: the copy follows, whole lines only.
        fs.appendFileSync(rollout, `${JSON.stringify(reply)}\n{"type":"resp`);
        t += 1_000;
        await machine.mirror('codex', SID);
        expect(fs.readFileSync(file!, 'utf8')).toBe(`${body}${JSON.stringify(reply)}\n`);
    });

    it("finds a running omp's session in omp's own folder, by how long the process has run, and copies it", async () => {
        const realHome = (fs.mkdirSync(home, { recursive: true }), fs.realpathSync(home));
        const cwd = path.join(realHome, 'proj');
        const folder = path.join(home, '.omp', 'agent', 'sessions', ompSessionDirName(cwd, realHome, fs.realpathSync(os.tmpdir())));
        fs.mkdirSync(folder, { recursive: true });
        const id = '01a1dd56-b194-77fb-b7bb-a033d7a19258';
        const begun = new Date(Date.now() - 1_000).toISOString().replace(/[:.]/g, '-');
        const file = path.join(folder, `${begun}_${id}.jsonl`);
        const body = `${JSON.stringify({ type: 'session', id, cwd })}\n`;
        fs.writeFileSync(file, body);
        codex = spawn(process.execPath, ['-e', 'setTimeout(() => {}, 120000)'], { stdio: 'ignore' });
        await new Promise(r => setTimeout(r, 300));

        const machine = new RemoteMachine('box', exec, path.join(dir, 'mirror'));
        await machine.refresh([], [codex.pid!]);
        expect(machine.unreadable).toBe(false);
        const pane = { pane_id: 'box/t4', agent: 'omp', cwd, pid: codex.pid!, argv: ['omp'], agent_session: null };
        expect(machine.piFind([pane])).toEqual([{ paneId: 'box/t4', value: `omp:id:${id}` }]);
        const copy = await machine.mirror('pi', id);
        expect(fs.readFileSync(copy!, 'utf8')).toBe(body);
    });

    it("finds a running agy's conversation by the presence lock it holds, in the terminal its environment names, and copies the transcript (X: @Orz_C)", async () => {
        const id = '6f1c2a9e-3b4d-4e5f-8a7b-0c1d2e3f4a5b';
        const root = path.join(home, '.gemini', 'antigravity-cli');
        const lock = path.join(root, 'presence', `${id}.lock`);
        fs.mkdirSync(path.dirname(lock), { recursive: true });
        fs.writeFileSync(lock, '');
        const logs = path.join(root, 'brain', id, '.system_generated', 'logs');
        fs.mkdirSync(logs, { recursive: true });
        const body = `${JSON.stringify({ type: 'USER_INPUT', content: 'hi' })}\n`;
        fs.writeFileSync(path.join(logs, 'transcript.jsonl'), body);
        // "agy": node under that name, its lock open on fd 3, in hc's terminal t9.
        const bin = path.join(dir, 'bin', 'agy');
        fs.mkdirSync(path.dirname(bin));
        fs.symlinkSync(process.execPath, bin);
        codex = spawn('sh', ['-c', 'exec 3<"$L"; exec "$B" -e "setTimeout(() => {}, 120000)"'], {
            env: { ...process.env, HOME: home, L: lock, B: bin, HC_TERMINAL_ID: 't9' },
            stdio: 'ignore',
        });
        await new Promise(r => setTimeout(r, 600));

        const machine = new RemoteMachine('box', exec, path.join(dir, 'mirror'));
        await machine.refresh([], [], true);
        expect(machine.unreadable).toBe(false);
        expect(machine.agySession('box/t9')).toBe(id);
        const copy = await machine.mirror('agy', id);
        expect(fs.readFileSync(copy!, 'utf8')).toBe(body);
    });
});
