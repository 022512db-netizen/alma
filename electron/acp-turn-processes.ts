/**
 * Stop takes the command the agent is running, not only the agent's turn.
 *
 * session/cancel ends codex's turn (turn_aborted), but the command codex had
 * started kept running to its end: `sleep 30` stopped on its third second
 * still slept 30 (Discord: jplay0647). The agent spawns its commands itself
 * (Alma advertises no ACP `terminal` capability, so there is no
 * terminal/kill to send), as descendants of the agent process Alma spawned:
 *
 *   npm exec → sh -c codex-acp → codex-acp → codex app-server → [sandbox-exec] → zsh -lc "sleep 30" → sleep
 *
 * The tree also holds the agent's own long-lived processes — that `sh -c`
 * wrapper, app-server, node_repl, MCP servers, a background terminal from an
 * earlier turn — which must survive a Stop. So the tree is read when a prompt
 * starts (the baseline); on Stop, a process that is new since then and whose
 * parent is not is a command of this turn when it is a shell (or the sandbox
 * wrapper codex runs one in), or when it leads a process group of its own.
 * The second matters: `zsh -lc "sleep 30"` execs `sleep` in place (and so
 * does sandbox-exec), so the command's pid shows as `sleep`; codex starts each
 * command in its own process group (it kills that group on a timeout). A new
 * helper that stays in its parent's group (node_repl) is left alone. A
 * command is killed with its process group (when it leads one) and every
 * descendant: SIGTERM, then SIGKILL after a grace.
 *
 * POSIX only; on Windows the turn's commands are left to session/cancel.
 */
import { execFile } from 'node:child_process';
import path from 'node:path';
import { descendantsOf } from './acp-dispose';

export interface ProcessInfo {
    pid: number;
    ppid: number;
    pgid: number;
    /** Executable name or path (`ps -o comm`). */
    comm: string;
}

/** Parse `ps -A -o pid=,ppid=,pgid=,comm=`; comm may contain spaces. */
export function parsePsDetailed(output: string): ProcessInfo[] {
    const rows: ProcessInfo[] = [];
    for (const line of output.split('\n')) {
        const m = line.trim().match(/^(\d+)\s+(\d+)\s+(\d+)\s+(.+)$/);
        if (m) rows.push({ pid: Number(m[1]), ppid: Number(m[2]), pgid: Number(m[3]), comm: m[4].trim() });
    }
    return rows;
}

export function listProcessesDetailed(): Promise<ProcessInfo[]> {
    if (process.platform === 'win32') return Promise.resolve([]);
    return new Promise(resolve => {
        execFile('ps', ['-A', '-o', 'pid=,ppid=,pgid=,comm='], { encoding: 'utf8', timeout: 3000 }, (err, stdout) => {
            resolve(err ? [] : parsePsDetailed(stdout));
        });
    });
}

/** What runs a model's command: a shell, or the sandbox wrapper codex starts one in. */
const COMMAND_ROOTS = new Set(['sh', 'bash', 'zsh', 'dash', 'ksh', 'fish', 'tcsh', 'csh', 'nu', 'pwsh', 'sandbox-exec', 'codex-linux-sandbox']);

export function isCommandRoot(comm: string): boolean {
    // A login shell shows as "-zsh".
    return COMMAND_ROOTS.has(path.basename(comm).replace(/^-/, ''));
}

/** The agent's tree (its pid and every descendant) — the baseline a turn is measured from. */
export function agentTree(agentPid: number, table: ProcessInfo[]): Set<number> {
    return new Set([agentPid, ...descendantsOf(agentPid, table)]);
}

export interface TurnCommandPlan {
    /** The commands' top processes (shells new this turn). */
    roots: ProcessInfo[];
    /** Every pid to signal: the roots and all their descendants. */
    pids: number[];
    /** Process groups the roots lead, signalled as a whole. */
    groups: number[];
}

/**
 * The commands the agent started since the baseline. `ownPgid` (Alma's group,
 * which the agent shares — it is not spawned detached) is never signalled as a group.
 */
export function turnCommands(agentPid: number, baseline: ReadonlySet<number>, table: ProcessInfo[], ownPgid?: number): TurnCommandPlan {
    const byPid = new Map(table.map(p => [p.pid, p]));
    const fresh = descendantsOf(agentPid, table).filter(pid => !baseline.has(pid));
    const freshSet = new Set(fresh);
    const leadsOwnGroup = (p: ProcessInfo) => p.pgid === p.pid && p.pgid !== byPid.get(p.ppid)?.pgid;
    const roots = fresh.map(pid => byPid.get(pid)!).filter(p => p && !freshSet.has(p.ppid) && (isCommandRoot(p.comm) || leadsOwnGroup(p)));
    const pids: number[] = [];
    const seen = new Set<number>();
    for (const root of roots) {
        for (const pid of [root.pid, ...descendantsOf(root.pid, table)]) {
            if (seen.has(pid)) continue;
            seen.add(pid);
            pids.push(pid);
        }
    }
    const groups = roots.filter(r => r.pgid === r.pid && r.pgid > 1 && r.pgid !== ownPgid).map(r => r.pgid);
    return { roots, pids, groups };
}

export interface KillTurnDeps {
    signal?: (pid: number, sig: NodeJS.Signals) => void;
    graceMs?: number;
    log?: (message: string) => void;
}

/** SIGTERM the plan now, SIGKILL whatever is left after the grace. Returns how many were signalled. */
export function killTurnCommands(plan: TurnCommandPlan, deps: KillTurnDeps = {}): number {
    const { signal = (pid, sig) => process.kill(pid, sig), graceMs = 2000, log = () => {} } = deps;
    if (plan.pids.length === 0 && plan.groups.length === 0) return 0;
    const send = (target: number, sig: NodeJS.Signals): boolean => {
        try {
            signal(target, sig);
            return true;
        } catch {
            return false; // ESRCH: already gone
        }
    };
    const fire = (sig: NodeJS.Signals): number => {
        let n = 0;
        // The group first: it also reaches a command's children that left the tree (`cmd &`).
        for (const g of plan.groups) if (send(-g, sig)) n++;
        for (const pid of plan.pids) if (send(pid, sig)) n++;
        return n;
    };
    log(`[ACP] Stop → killing the turn's command(s): ${plan.roots.map(r => `${r.pid} ${path.basename(r.comm)}`).join(', ')} (${plan.pids.length} process(es))`);
    const n = fire('SIGTERM');
    if (graceMs > 0) {
        const timer = setTimeout(() => fire('SIGKILL'), graceMs);
        timer.unref?.();
    }
    return n;
}
