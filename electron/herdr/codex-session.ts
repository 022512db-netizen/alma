import fs from 'fs';
import os from 'os';
import path from 'path';

/**
 * Names the session of a Codex pane when herdr can't.
 *
 * herdr learns a Codex pane's session from its SessionStart hook, which
 * gives up when the hook input has no transcript_path, and Codex only
 * writes its rollout file with the first message. So a Codex tab opened
 * from the phone never names its session, and the phone can't show its
 * chat. This finds the rollout instead: a Codex TUI thread in the pane's
 * folder, started around when the pane first showed Codex, that no other
 * pane has. Only an answer that fits one pane alone is given.
 */

interface Pane {
    pane_id: string;
    cwd?: string | null;
    agent?: string | null;
    agent_session?: { agent?: string; value?: string } | null;
}

interface Rollout {
    id: string;
    cwd: string;
    started: number;
}

/** How long before the pane showed Codex its thread may have started. */
const LEAD_MS = 60_000;

export class CodexSessionFinder {
    /** When each Codex pane without a session was first seen. */
    private firstSeen = new Map<string, number>();
    private metas = new Map<string, Rollout | null>();
    private reported = new Set<string>();

    constructor(
        private readonly home = os.homedir(),
        private readonly now = () => Date.now(),
    ) {}

    /** The sessions to report for this snapshot's panes, as pane → thread ID. */
    find(panes: Pane[]): { paneId: string; sessionId: string }[] {
        const waiting = panes.filter(p => p.agent === 'codex' && !p.agent_session?.value && p.cwd);
        const ids = new Set(waiting.map(p => p.pane_id));
        for (const id of this.firstSeen.keys()) if (!ids.has(id)) this.firstSeen.delete(id);
        if (waiting.length === 0) return [];
        const t = this.now();
        for (const p of waiting) if (!this.firstSeen.has(p.pane_id)) this.firstSeen.set(p.pane_id, t);

        const claimed = new Set(panes.map(p => p.agent_session?.value).filter((v): v is string => !!v));
        const since = Math.min(...this.firstSeen.values()) - LEAD_MS;
        const rollouts = this.recent(since).filter(r => !claimed.has(r.id) && !this.reported.has(r.id));
        const fits = new Map(
            waiting.map(p => {
                const seen = this.firstSeen.get(p.pane_id) ?? t;
                return [p.pane_id, rollouts.filter(r => r.cwd === p.cwd && r.started >= seen - LEAD_MS)] as const;
            }),
        );
        const out: { paneId: string; sessionId: string }[] = [];
        for (const [paneId, list] of fits) {
            if (list.length !== 1) continue;
            const id = list[0].id;
            // Another pane that could have it too: neither is sure.
            if ([...fits].some(([other, l]) => other !== paneId && l.some(r => r.id === id))) continue;
            this.reported.add(id);
            out.push({ paneId, sessionId: id });
        }
        return out;
    }

    /** Codex TUI rollouts written since `since`, from today's and yesterday's folders. */
    private recent(since: number): Rollout[] {
        const root = path.join(this.home, '.codex', 'sessions');
        const days = new Set([0, 1].map(back => dayDir(new Date(this.now() - back * 86_400_000))));
        const out: Rollout[] = [];
        for (const day of days) {
            const dir = path.join(root, day);
            let names: string[];
            try {
                names = fs.readdirSync(dir).filter(n => n.startsWith('rollout-') && n.endsWith('.jsonl'));
            } catch {
                continue;
            }
            for (const name of names) {
                const file = path.join(dir, name);
                try {
                    if (fs.statSync(file).mtimeMs < since) continue;
                } catch {
                    continue;
                }
                if (!this.metas.has(file)) this.metas.set(file, readMeta(file));
                const meta = this.metas.get(file);
                if (meta && meta.started >= since) out.push(meta);
            }
        }
        return out;
    }
}

function dayDir(d: Date): string {
    const pad = (n: number) => String(n).padStart(2, '0');
    return path.join(String(d.getFullYear()), pad(d.getMonth() + 1), pad(d.getDate()));
}

/** The thread a rollout's first line describes, if it is an interactive Codex's. */
export function readMeta(file: string): Rollout | null {
    let fd: number | undefined;
    try {
        fd = fs.openSync(file, 'r');
        // The first line carries Codex's whole system prompt.
        const buf = Buffer.alloc(512 * 1024);
        const n = fs.readSync(fd, buf, 0, buf.length, 0);
        const text = buf.subarray(0, n).toString('utf8');
        const end = text.indexOf('\n');
        if (end < 0) return null;
        const line = JSON.parse(text.slice(0, end)) as { type?: string; payload?: Record<string, unknown> };
        const p = line.payload;
        if (line.type !== 'session_meta' || !p) return null;
        if (typeof p.originator === 'string' && !p.originator.startsWith('codex-tui')) return null;
        const id = typeof p.id === 'string' ? p.id : null;
        const cwd = typeof p.cwd === 'string' ? p.cwd : null;
        const started = typeof p.timestamp === 'string' ? Date.parse(p.timestamp) : NaN;
        if (!id || !cwd || !Number.isFinite(started)) return null;
        return { id, cwd, started };
    } catch {
        return null;
    } finally {
        if (fd !== undefined) fs.closeSync(fd);
    }
}
