// Claude sessions for panes the herdr command line left unnamed.
//
// herdr learns a Claude pane's session from its Claude Code hook
// (`herdr integration install claude`). Without the hook, or with one that
// is out of date, the pane says it runs claude but names no session, and
// Alma's chat view stayed on "No conversation yet" while the terminal showed
// the talk (Discord: mamba). Claude Code itself writes
// `~/.claude/sessions/<pid>.json` with the session and folder it is in, so
// the live Claude in the pane's folder is its session, when exactly one fits.

import fs from 'fs';
import path from 'path';

export interface UnnamedPane {
    pane_id: string;
    agent?: string | null;
    cwd?: string | null;
    foreground_cwd?: string | null;
    agent_session?: { value?: string } | null;
}

export interface LiveClaude {
    id: string;
    cwd: string;
}

function pidAlive(pid: number): boolean {
    if (!pid) return false;
    try {
        process.kill(pid, 0);
        return true;
    } catch (err) {
        // EPERM: it runs, as another user.
        return (err as NodeJS.ErrnoException).code === 'EPERM';
    }
}

/** A folder as one string whatever the separators, and on Windows whatever the case. */
function samePath(p: string): string {
    if (!p) return '';
    const resolved = path.resolve(p).replace(/[\\/]+$/, '');
    return process.platform === 'win32' ? resolved.toLowerCase() : resolved;
}

/** The Claude Code sessions running now, from the files each one keeps. */
export function liveClaudeSessions(home: string, alive: (pid: number) => boolean = pidAlive): LiveClaude[] {
    const dir = path.join(home, '.claude', 'sessions');
    let names: string[];
    try {
        names = fs.readdirSync(dir).filter(n => /^\d+\.json$/.test(n));
    } catch {
        return [];
    }
    const out: LiveClaude[] = [];
    for (const name of names) {
        if (!alive(Number(name.slice(0, -5)))) continue;
        try {
            const j = JSON.parse(fs.readFileSync(path.join(dir, name), 'utf8')) as { sessionId?: unknown; cwd?: unknown };
            if (typeof j.sessionId !== 'string' || !/^[\w-]{8,}$/.test(j.sessionId) || typeof j.cwd !== 'string') continue;
            out.push({ id: j.sessionId, cwd: samePath(j.cwd) });
        } catch {
            /* being rewritten */
        }
    }
    return out;
}

/**
 * Claude panes without a session, each with the one live Claude in its folder
 * that no other pane has. A folder with two candidates, or a candidate two
 * unnamed panes could claim, names nothing: a wrong chat is worse than none.
 */
export function claudeSessionsByFolder(panes: UnnamedPane[], live: LiveClaude[]): { paneId: string; sessionId: string }[] {
    const claimed = new Set(panes.map(p => p.agent_session?.value).filter(Boolean));
    const free = live.filter(s => !claimed.has(s.id));
    const missing = panes.filter(p => p.agent === 'claude' && !p.agent_session?.value);
    const fits = new Map(missing.map(p => [p.pane_id, free.filter(s => s.cwd === samePath(p.foreground_cwd || p.cwd || ''))] as const));
    const out: { paneId: string; sessionId: string }[] = [];
    for (const [paneId, list] of fits) {
        if (list.length !== 1) continue;
        const id = list[0].id;
        if ([...fits].some(([other, l]) => other !== paneId && l.some(s => s.id === id))) continue;
        out.push({ paneId, sessionId: id });
    }
    return out;
}
