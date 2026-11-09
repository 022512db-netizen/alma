import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { RemoteMachine, lookScript, machineOf, mirrorPath, parseLook, remoteAddress, syncCopy, type MachineExec } from './core-machine';

const SID = '019a5e2c-1111-7222-8333-944455556666';

/** A remote machine's files, and an exec that answers the lines core-machine sends the way sh would. */
function fakeMachine(files: Map<string, string>, look: () => string): { exec: MachineExec; lines: string[] } {
    const lines: string[] = [];
    const exec: MachineExec = async (_machine, line) => {
        lines.push(line);
        const ok = (text: string | Buffer) => ({ code: 0, stdout: Buffer.isBuffer(text) ? text : Buffer.from(text) });
        if (line.includes('pgrep codex')) return ok(look());
        const head = /^head -n 1 '(.+)'$/.exec(line);
        if (head) {
            const text = files.get(head[1]);
            return text === undefined ? { code: 1, stdout: Buffer.alloc(0) } : ok(text.slice(0, text.indexOf('\n') + 1));
        }
        if (line.includes('.codex/sessions') && line.includes('ls -t')) {
            const hit = [...files.keys()].find(f => f.endsWith(`-${SID}.jsonl`));
            return ok(hit ? `N ${hit}\n` : '');
        }
        const copy = /^f='(.+?)'; .*tail -c \+(\d+) "\$f" \| head -c (\d+)$/.exec(line);
        if (copy) {
            const text = files.get(copy[1]);
            if (text === undefined) return { code: 3, stdout: Buffer.alloc(0) };
            const buf = Buffer.from(text);
            const from = Number(copy[2]) - 1;
            return ok(Buffer.concat([Buffer.from(`${buf.length}\n`), buf.subarray(from, from + Number(copy[3]))]));
        }
        return { code: 127, stdout: Buffer.alloc(0) };
    };
    return { exec, lines };
}

const pad = (n: number) => String(n).padStart(2, '0');

describe('herdr-core machines', () => {
    let dir: string;
    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-hc-machine-'));
    });
    afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

    it("knows another machine's terminals by their address", () => {
        expect(machineOf('t7')).toBeNull();
        expect(machineOf('box/t7')).toBe('box');
        expect(remoteAddress('box', 't7')).toBe('box/t7');
        expect(remoteAddress('box', 'box/t7')).toBe('box/t7');
    });

    it('asks after the Claude processes it is given, and nothing a pid could smuggle in', () => {
        const script = lookScript([42, -1, 1.5, 77]);
        expect(script).toContain('for p in 42 77; do');
    });

    it("reads a look: Codex processes on the machine's clock, as this hc addresses their panes", () => {
        const localNow = 1_800_000_000_000;
        const rollout = '/home/u/.codex/sessions/2026/11/09/rollout-2026-11-09T10-00-00-' + SID + '.jsonl';
        const text = [
            'now 1800000100', // the machine is 100 s ahead
            'home /home/u',
            'P   501 01:05 /usr/bin/codex HOME=/home/u HC_TERMINAL_ID=t7',
            'P   502 1-00:00:00 /usr/bin/codex app-server --managed-daemon HC_TERMINAL_ID=t3',
            'P   503 00:10 /usr/bin/codex resume ' + SID + ' HC_TERMINAL_ID=t8',
            'L p501',
            'L f5',
            `L n${rollout}`,
            `F 1800000090 2048 ${rollout}`,
            'C\t900\t/home/u/.claude\t{ "sessionId": "abcdef12-3456", "cwd": "/home/u/proj" }',
            'C\t901\t/home/u/.claude\tnot json',
            'noise',
        ].join('\n');
        const look = parseLook(text, 'box', localNow);
        expect(look.skew).toBe(100_000);
        expect(look.home).toBe('/home/u');
        expect(look.codex).toEqual([
            { paneId: 'box/t7', started: 1_800_000_100_000 - 65_000, rollout },
            { paneId: 'box/t8', resume: SID, started: 1_800_000_100_000 - 10_000 },
        ]);
        expect(look.files.get(rollout)).toEqual({ mtimeMs: 1_800_000_090_000, size: 2048 });
        expect([...look.claude]).toEqual([[900, { id: 'abcdef12-3456', cwd: '/home/u/proj', dir: '/home/u/.claude' }]]);
    });

    it("takes a rollout lsof names by its real path for the one listed under the machine's home", () => {
        const listed = `/home/u/.codex/sessions/2026/11/09/rollout-2026-11-09T10-00-00-${SID}.jsonl`;
        const real = `/private${listed}`;
        const text = ['now 1800000000', 'home /home/u', 'P 501 00:10 codex HC_TERMINAL_ID=t7', 'L p501', `L n${real}`, `F 1800000000 10 ${listed}`].join('\n');
        expect(parseLook(text, 'box', 1_800_000_000_000).codex).toEqual([{ paneId: 'box/t7', started: 1_800_000_000_000 - 10_000, rollout: listed }]);
    });

    it('copies whole lines only, goes on from where the copy ends, and starts over when the file is replaced', async () => {
        const remote = '/home/u/.codex/sessions/r.jsonl';
        const files = new Map([[remote, '{"a":1}\n{"b":']]);
        const { exec } = fakeMachine(files, () => '');
        const local = mirrorPath(dir, 'box', remote);
        await syncCopy(exec, 'box', remote, local);
        expect(fs.readFileSync(local, 'utf8')).toBe('{"a":1}\n');
        files.set(remote, '{"a":1}\n{"b":2}\n{"c":3}\n');
        await syncCopy(exec, 'box', remote, local);
        expect(fs.readFileSync(local, 'utf8')).toBe('{"a":1}\n{"b":2}\n{"c":3}\n');
        files.set(remote, '{"z":0}\n');
        await syncCopy(exec, 'box', remote, local);
        expect(fs.readFileSync(local, 'utf8')).toBe('{"z":0}\n');
    });

    it("finds the thread a remote Codex is in from that machine's processes and rollouts, and copies its transcript here", async () => {
        const now = Date.now();
        const d = new Date(now);
        const day = `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())}`;
        const rollout = `/home/u/.codex/sessions/${day}/rollout-2026-11-09T10-00-00-${SID}.jsonl`;
        const meta = { type: 'session_meta', payload: { id: SID, cwd: '/home/u/proj', timestamp: new Date(now - 20_000).toISOString(), originator: 'codex-tui' } };
        const body = `${JSON.stringify(meta)}\n${JSON.stringify({ type: 'response_item', payload: { type: 'message', role: 'user', content: [] } })}\n`;
        const files = new Map([[rollout, body]]);
        const look = () =>
            [
                `now ${Math.floor(Date.now() / 1000)}`,
                'home /home/u',
                'P 501 00:30 codex HC_TERMINAL_ID=t7',
                'L p501',
                `L n${rollout}`,
                `F ${Math.floor(now / 1000)} ${body.length} ${rollout}`,
            ].join('\n');
        const { exec } = fakeMachine(files, look);
        const machine = new RemoteMachine('box', exec, dir);
        const pane = { pane_id: 'box/t7', cwd: '/home/u/proj', agent: 'codex', agent_session: null };
        await machine.refresh();
        expect(machine.home).toBe('/home/u');
        expect(machine.codex.find([pane])).toEqual([{ paneId: 'box/t7', sessionId: SID }]);

        const file = await machine.mirror('codex', SID);
        expect(file).toBe(mirrorPath(dir, 'box', rollout));
        expect(fs.readFileSync(file!, 'utf8')).toBe(body);
    });

    it('says so when hc cannot run anything on the machine', async () => {
        const machine = new RemoteMachine('win', async () => ({ code: 1, stdout: Buffer.from("'export' is not recognized") }), dir);
        await machine.refresh();
        expect(machine.unreadable).toBe(true);
        expect(machine.codex.find([{ pane_id: 'win/t1', cwd: 'C:\\x', agent: 'codex', agent_session: null }])).toEqual([]);
    });
});
