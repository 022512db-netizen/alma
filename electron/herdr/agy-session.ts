import { execFile } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { promisify } from 'util';

import { coreId } from './core-snapshot';

const run = promisify(execFile);

/**
 * Names the conversation of each Antigravity (agy) pane.
 *
 * agy has no herdr integration that reports its session, and its session
 * files (~/.gemini/antigravity-cli/implicit/*.pb) are encrypted. What it does
 * leave is a lock file per conversation it has open,
 * `presence/<conversation id>.lock`, which the process keeps open while it
 * runs, and a readable transcript of the conversation under
 * `brain/<conversation id>/.system_generated/logs/`. The pane comes from the
 * process's environment: HERDR_PANE_ID in the old herdr, HC_TERMINAL_ID
 * (the terminal's address) in herdr-core.
 */

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function agyRoot(home = os.homedir()): string {
    return path.join(home, '.gemini', 'antigravity-cli');
}

/** The conversation a presence lock names, when the path is one. */
export function presenceConversation(file: string): string | null {
    const m = /\/antigravity-cli\/presence\/([^/]+)\.lock$/.exec(file);
    return m && UUID.test(m[1]) ? m[1].toLowerCase() : null;
}

/** The pane a process's command line and environment name, as the hub's snapshot calls it. */
export function agyPaneOf(command: string): string | null {
    const core = /(?:^|\s)HC_TERMINAL_ID=(\S+)/.exec(command)?.[1];
    if (core) return coreId(core);
    return /(?:^|\s)HERDR_PANE_ID=(\S+)/.exec(command)?.[1] ?? null;
}

/** `ps -ww -E -o pid=,command=` output → PID → pane. */
export function parseAgyPs(text: string): Map<string, string> {
    const out = new Map<string, string>();
    for (const line of text.split('\n')) {
        const m = /^\s*(\d+)\s+(.*)$/.exec(line);
        if (!m) continue;
        const pane = agyPaneOf(m[2]);
        if (pane) out.set(m[1], pane);
    }
    return out;
}

/**
 * `lsof -Fpn` output → PID → the conversation whose lock it has open. A
 * process holding several (it switched conversations without letting the
 * first go) is in the one whose lock was written last.
 */
export function parseLsofPresence(text: string, writtenAt: (file: string) => number = mtime): Map<string, string> {
    const best = new Map<string, { id: string; at: number }>();
    let pid = '';
    for (const line of text.split('\n')) {
        if (line.startsWith('p')) pid = line.slice(1);
        else if (line.startsWith('n') && pid) {
            const id = presenceConversation(line.slice(1));
            if (!id) continue;
            const at = writtenAt(line.slice(1));
            const had = best.get(pid);
            if (!had || at > had.at) best.set(pid, { id, at });
        }
    }
    return new Map([...best].map(([pid, v]) => [pid, v.id]));
}

function mtime(file: string): number {
    try {
        return fs.statSync(file).mtimeMs;
    } catch {
        return 0;
    }
}

/** The running agy processes in herdr panes: pane → conversation. macOS and Linux only. */
export async function agyConversations(): Promise<Map<string, string>> {
    const out = new Map<string, string>();
    if (process.platform !== 'darwin' && process.platform !== 'linux') return out;
    let pids: string[];
    try {
        pids = (await run('pgrep', ['-x', 'agy'], { timeout: 2_000 })).stdout.split('\n').filter(Boolean);
    } catch {
        return out;
    }
    if (pids.length === 0) return out;
    if (process.platform === 'linux') {
        for (const pid of pids) {
            try {
                const env = fs.readFileSync(`/proc/${pid}/environ`, 'utf8').split('\0').join(' ');
                const pane = agyPaneOf(env);
                if (!pane) continue;
                let best: { id: string; at: number } | null = null;
                for (const fd of fs.readdirSync(`/proc/${pid}/fd`)) {
                    let target: string;
                    try {
                        target = fs.readlinkSync(`/proc/${pid}/fd/${fd}`);
                    } catch {
                        continue;
                    }
                    const id = presenceConversation(target);
                    if (!id) continue;
                    const at = mtime(target);
                    if (!best || at > best.at) best = { id, at };
                }
                if (best) out.set(pane, best.id);
            } catch {
                /* gone, or not ours */
            }
        }
        return out;
    }
    const stdout = async (cmd: string, args: string[]) => {
        try {
            return (await run(cmd, args, { timeout: 3_000, maxBuffer: 16 * 1024 * 1024 })).stdout;
        } catch (err) {
            // ps and lsof exit non-zero when one PID is gone, yet print the rest.
            return String((err as { stdout?: unknown }).stdout ?? '');
        }
    };
    const [ps, lsof] = await Promise.all([
        stdout('ps', ['-ww', '-E', '-o', 'pid=,command=', '-p', pids.join(',')]),
        stdout('lsof', ['-a', '-p', pids.join(','), '-d', '0-999', '-Fpn']),
    ]);
    const panes = parseAgyPs(ps);
    for (const [pid, id] of parseLsofPresence(lsof)) {
        const pane = panes.get(pid);
        if (pane) out.set(pane, id);
    }
    return out;
}

/** The transcript agy writes for a conversation, once it has one. */
export function findAgyTranscript(id: string, home = os.homedir()): string | null {
    if (!UUID.test(id)) return null;
    const file = path.join(agyRoot(home), 'brain', id, '.system_generated', 'logs', 'transcript.jsonl');
    return fs.existsSync(file) ? file : null;
}

/**
 * Keeps the pane → conversation map up to date while agy panes exist,
 * looking every few seconds (a `/new` or a resume moves a pane to another
 * conversation without any snapshot change), and calls `changed` when it
 * moves.
 */
export class AgySessions {
    private map = new Map<string, string>();
    private running = false;
    private timer: NodeJS.Timeout | null = null;
    private wanted = false;

    constructor(
        private readonly changed: () => void,
        private readonly look: () => Promise<Map<string, string>> = agyConversations,
        private readonly everyMs = 4_000
    ) {}

    get(paneId: string): string | undefined {
        return this.map.get(paneId);
    }

    /** Called with each snapshot: looks while any pane runs agy, stops when none does. */
    panes(hasAgy: boolean): void {
        this.wanted = hasAgy;
        if (!hasAgy) {
            if (this.timer) clearTimeout(this.timer);
            this.timer = null;
            if (this.map.size) {
                this.map = new Map();
                this.changed();
            }
            return;
        }
        if (!this.timer && !this.running) void this.tick();
    }

    private async tick(): Promise<void> {
        this.timer = null;
        if (!this.wanted) return;
        this.running = true;
        let next: Map<string, string>;
        try {
            next = await this.look();
        } catch {
            next = this.map;
        } finally {
            this.running = false;
        }
        const same = next.size === this.map.size && [...next].every(([k, v]) => this.map.get(k) === v);
        this.map = next;
        if (!same) this.changed();
        if (this.wanted) {
            this.timer = setTimeout(() => void this.tick(), this.everyMs);
            this.timer.unref?.();
        }
    }
}
