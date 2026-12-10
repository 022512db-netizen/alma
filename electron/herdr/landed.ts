// Whether each agent's folder has landed: its changes are all in the remote's
// default branch (origin/HEAD, else origin/main or origin/master), or it
// still holds uncommitted changes or commits the default branch doesn't have.
// The desktop marks each chat's sidebar row with it, so a chat whose work was
// never merged (and so never released) doesn't go unnoticed.
//
// Only git, never the network: origin/<default> is as fresh as the last
// fetch or push from any checkout of the repository. A branch squash-merged
// on GitHub still reads as landed once the ref is fresh, because a branch
// counts as landed when merging it into the default branch changes nothing.

import { execFile } from 'child_process';

export type HerdrLandedState = 'dirty' | 'ahead' | 'landed';

export interface HerdrLanded {
    /** dirty: uncommitted changes; ahead: commits the default branch lacks; landed: neither. */
    state: HerdrLandedState;
    /** The branch checked out, '' when detached. */
    branch: string;
    /** The remote default branch compared against, e.g. "origin/main". */
    base: string;
    /** Commits on HEAD not in base (0 when their changes are all there anyway). */
    ahead: number;
    /** Changed, added or untracked paths in the working tree. */
    changes: number;
}

/** Runs git in a folder; resolves its stdout, rejects on a non-zero exit. */
export type GitRun = (args: string[], cwd: string) => Promise<string>;

const defaultRun: GitRun = (args, cwd) =>
    new Promise((resolve, reject) => {
        execFile(
            'git',
            // No optional locks: a status must never hold the index lock an agent's commit wants.
            ['--no-optional-locks', ...args],
            { cwd, timeout: 15_000, maxBuffer: 8 * 1024 * 1024, env: { ...process.env, GIT_TERMINAL_PROMPT: '0' } },
            (err, stdout) => (err ? reject(err) : resolve(String(stdout)))
        );
    });

const TTL = 15_000;

/** The remote default branch's ref, e.g. "origin/main"; '' when there is none. */
async function baseOf(run: GitRun, cwd: string): Promise<string> {
    const head = (await run(['symbolic-ref', '--short', '-q', 'refs/remotes/origin/HEAD'], cwd).catch(() => '')).trim();
    if (head.startsWith('origin/')) return head;
    for (const ref of ['origin/main', 'origin/master']) {
        const ok = await run(['rev-parse', '--verify', '-q', ref + '^{commit}'], cwd).then(
            () => true,
            () => false
        );
        if (ok) return ref;
    }
    return '';
}

/** What cwd holds that base doesn't; null when it isn't a repository with a remote default branch. */
export async function landedOf(cwd: string, run: GitRun = defaultRun): Promise<HerdrLanded | null> {
    let branch: string;
    try {
        branch = (await run(['rev-parse', '--abbrev-ref', 'HEAD'], cwd)).trim();
    } catch {
        return null; // not a repository, or no commit yet
    }
    if (branch === 'HEAD') branch = '';
    const base = await baseOf(run, cwd);
    if (!base) return null;
    const status = await run(['status', '--porcelain'], cwd).catch(() => null);
    if (status === null) return null;
    const changes = status.split('\n').filter(l => l.trim()).length;
    let ahead = Number.parseInt((await run(['rev-list', '--count', base + '..HEAD'], cwd).catch(() => '0')).trim(), 10) || 0;
    if (ahead > 0 && (await mergesToNothing(run, cwd, base))) ahead = 0;
    return { state: changes > 0 ? 'dirty' : ahead > 0 ? 'ahead' : 'landed', branch, base, ahead, changes };
}

/**
 * Whether merging HEAD into base leaves base's tree as it is: HEAD's commits
 * are in base by content (squashed, rebased or cherry-picked there). Needs
 * git 2.38's merge-tree --write-tree; an older git, or a conflict, says no.
 */
async function mergesToNothing(run: GitRun, cwd: string, base: string): Promise<boolean> {
    try {
        const merged = (await run(['merge-tree', '--write-tree', base, 'HEAD'], cwd)).split('\n')[0].trim();
        const tree = (await run(['rev-parse', base + '^{tree}'], cwd)).trim();
        return !!merged && merged === tree;
    } catch {
        return false;
    }
}

interface Entry {
    at: number;
    value: HerdrLanded | null;
    pending?: Promise<HerdrLanded | null>;
}

export class HerdrLandedCache {
    private cache = new Map<string, Entry>();
    private running = 0;
    private waiting: (() => void)[] = [];

    constructor(
        private run: GitRun = defaultRun,
        private now: () => number = Date.now,
        private limit = 4
    ) {}

    /** Each pane's folder's state, by pane id; panes outside a repository with a remote are left out. */
    async forPanes(panes: { pane: string; cwd: string }[]): Promise<Record<string, HerdrLanded>> {
        const byCwd = new Map<string, string[]>();
        for (const p of panes) {
            if (!p.cwd) continue;
            const list = byCwd.get(p.cwd) ?? [];
            list.push(p.pane);
            byCwd.set(p.cwd, list);
        }
        const out: Record<string, HerdrLanded> = {};
        const found = await Promise.all([...byCwd.keys()].map(cwd => this.forFolder(cwd).catch(() => null)));
        [...byCwd.values()].forEach((ids, i) => {
            const v = found[i];
            if (v) for (const id of ids) out[id] = v;
        });
        return out;
    }

    forFolder(cwd: string): Promise<HerdrLanded | null> {
        const hit = this.cache.get(cwd);
        if (hit?.pending) return hit.pending;
        if (hit && this.now() - hit.at < TTL) return Promise.resolve(hit.value);
        const pending = this.slot(() => landedOf(cwd, this.run)).then(
            value => {
                this.cache.set(cwd, { at: this.now(), value });
                return value;
            },
            () => {
                this.cache.set(cwd, { at: this.now(), value: hit?.value ?? null });
                return hit?.value ?? null;
            }
        );
        this.cache.set(cwd, { at: hit?.at ?? 0, value: hit?.value ?? null, pending });
        return pending;
    }

    private async slot<T>(fn: () => Promise<T>): Promise<T> {
        if (this.running >= this.limit) await new Promise<void>(r => this.waiting.push(r));
        this.running++;
        try {
            return await fn();
        } finally {
            this.running--;
            this.waiting.shift()?.();
        }
    }
}
