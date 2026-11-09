import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import { CodexSessionFinder, parseCodexCommand, parseLsofRollouts, parseRolloutMeta, type CodexProcess, type Rollout, type RolloutFiles } from './codex-session';

/**
 * herdr-core's other machines, as Alma reads them.
 *
 * hc lists the terminals of every machine it is connected to (`box/t7`), but
 * an agent's session files are on that machine's disk and its processes in
 * that machine's process list. Read here, a Codex in a remote terminal never
 * had its thread found, so the phone's chat said "No conversation yet" over
 * an agent that had been talking for an hour. The machine is read through hc
 * instead: one `machine.exec` look at its Codex processes, its recent
 * rollouts and its Claude session files every few seconds, and the
 * transcript itself copied here a piece at a time, so the chat reads it as
 * it reads a local one.
 */

/** The machine of a terminal address (`box/t7` → `box`); null for this machine's own. */
export function machineOf(address: string): string | null {
    const m = /^([^/]+)\/(.+)$/.exec(address);
    return m ? m[1] : null;
}

/** A terminal ID as a process on `machine` knows it (HC_TERMINAL_ID=t7), as this machine's hc addresses it. */
export function remoteAddress(machine: string, id: string): string {
    return id.includes('/') ? id : `${machine}/${id}`;
}

/** Runs a shell line on a machine: its exit code and what it wrote. */
export type MachineExec = (machine: string, line: string, timeoutS: number) => Promise<{ code: number | null; stdout: Buffer }>;

const shq = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`;

/** How long one look at a machine is reused. */
const LOOK_TTL_MS = 5_000;
/** Rollouts written within this many days are listed. */
const LOOK_DAYS = 7;
/** How long a found transcript path is trusted before looking for a newer one (a resumed Codex goes on in a new file). */
const PATH_TTL_MS = 60_000;
/** How much of a transcript one copy takes. */
const CHUNK = 4 * 1024 * 1024;
/** How often a transcript is copied again at most. */
const SYNC_MS = 800;

/**
 * The look at a machine, as one POSIX sh script. Every line it prints starts
 * with what it is:
 *   now <epoch s> / home <dir>
 *   P <pid> <etime> <command line and environment>   a Codex process
 *   L <lsof -Fpn line>                                what Codex processes have open
 *   F <mtime s> <size> <path>                         a recent rollout
 *   C\t<pid>\t<config dir>\t<sessions/<pid>.json>     a Claude's session file
 */
export function lookScript(claudePids: number[]): string {
    const claude = claudePids.filter(p => Number.isInteger(p) && p > 0).join(' ');
    return `export LC_ALL=C
echo "now $(date +%s)"
echo "home $HOME"
os=$(uname)
pids=$(pgrep codex 2>/dev/null | tr '\\n' ' ')
if [ -n "$pids" ]; then
  if [ "$os" = Darwin ]; then
    csv=$(echo $pids | tr ' ' ',')
    ps -ww -E -o pid=,etime=,command= -p "$csv" 2>/dev/null | sed 's/^/P /'
    lsof -a -p "$csv" -d 0-999 -Fpn 2>/dev/null | sed 's/^/L /'
  else
    for p in $pids; do
      e=$(ps -o etime= -p "$p" 2>/dev/null | tr -d ' ')
      [ -n "$e" ] || continue
      c=$( (tr '\\0\\n' '  ' < /proc/$p/cmdline; tr '\\0\\n' '  ' < /proc/$p/environ) 2>/dev/null)
      echo "P $p $e $c"
      echo "L p$p"
      for f in /proc/$p/fd/*; do
        t=$(readlink "$f" 2>/dev/null) || continue
        case "$t" in */sessions/*/rollout-*.jsonl) echo "L n$t" ;; esac
      done
    done
  fi
fi
d="$HOME/.codex/sessions"
if [ -d "$d" ]; then
  if [ "$os" = Darwin ]; then
    find "$d" -name 'rollout-*.jsonl' -mtime -${LOOK_DAYS} -exec stat -f 'F %m %z %N' {} + 2>/dev/null
  else
    find "$d" -name 'rollout-*.jsonl' -mtime -${LOOK_DAYS} -exec stat -c 'F %Y %s %n' {} + 2>/dev/null
  fi
fi
for p in ${claude}; do
  for c in "\${CLAUDE_CONFIG_DIR:-}" "$HOME/.claude"; do
    if [ -n "$c" ] && [ -f "$c/sessions/$p.json" ]; then
      printf 'C\\t%s\\t%s\\t' "$p" "$c"; tr '\\n\\t' '  ' < "$c/sessions/$p.json"; echo
      break
    fi
  done
done
`;
}

export interface ClaudeRemoteSession {
    id: string;
    cwd: string | null;
    dir: string;
}

export interface MachineLook {
    /** Its clock minus this one's, in ms. */
    skew: number;
    home: string;
    codex: CodexProcess[];
    files: Map<string, { mtimeMs: number; size: number }>;
    claude: Map<number, ClaudeRemoteSession>;
}

/** `ps -o etime=`'s `[[dd-]hh:]mm:ss`, in ms; null when it isn't that. */
function etimeMs(raw: string): number | null {
    const m = raw.trim().match(/^(?:(\d+)-)?(?:(\d+):)?(\d+):(\d+)$/);
    if (!m) return null;
    const [, d, h, min, sec] = m.map(x => Number(x ?? 0));
    return (((d * 24 + h) * 60 + min) * 60 + sec) * 1000;
}

/**
 * What lookScript printed on `machine`, read at `localNow`. A Codex
 * process's start is its machine's clock minus how long it has run, and its
 * pane is this hc's address for it. `isSide` says whether a rollout is a side
 * thread once its first line is known.
 */
export function parseLook(text: string, machine: string, localNow: number, isSide: (file: string) => boolean = () => false): MachineLook {
    let remoteNow = localNow;
    let home = '';
    const procs: { pid: string; age: number; command: string }[] = [];
    const lsof: string[] = [];
    const files = new Map<string, { mtimeMs: number; size: number }>();
    const claude = new Map<number, ClaudeRemoteSession>();
    for (const line of text.split('\n')) {
        if (line.startsWith('now ')) {
            const s = Number(line.slice(4));
            if (Number.isFinite(s) && s > 0) remoteNow = s * 1000;
        } else if (line.startsWith('home ')) home = line.slice(5);
        else if (line.startsWith('P ')) {
            const m = /^P\s+(\d+)\s+(\S+)\s(.*)$/.exec(line);
            const age = m ? etimeMs(m[2]) : null;
            if (m && age !== null) procs.push({ pid: m[1], age, command: m[3] });
        } else if (line.startsWith('L ')) lsof.push(line.slice(2));
        else if (line.startsWith('F ')) {
            const m = /^F (\d+) (\d+) (.+)$/.exec(line);
            if (m) files.set(m[3], { mtimeMs: Number(m[1]) * 1000, size: Number(m[2]) });
        } else if (line.startsWith('C\t')) {
            const [, pid, dir, json] = line.split('\t');
            try {
                const j = JSON.parse(json) as { sessionId?: unknown; cwd?: unknown };
                if (typeof j.sessionId === 'string' && /^[\w-]{8,}$/.test(j.sessionId))
                    claude.set(Number(pid), { id: j.sessionId, cwd: typeof j.cwd === 'string' ? j.cwd : null, dir });
            } catch {
                /* being rewritten */
            }
        }
    }
    // lsof names an open file by its real path, the listing by $HOME's: a
    // home through a symlink (/tmp on macOS, a moved /home) gave a rollout
    // under two names, and the open one matched nothing listed. A rollout's
    // name carries its thread's id, so the listed file of that name is it.
    const listed = new Map<string, string>();
    for (const file of files.keys()) listed.set(path.posix.basename(file), file);
    const named = lsof.map(l => {
        if (!l.startsWith('n')) return l;
        const file = l.slice(1);
        return files.has(file) ? l : `n${listed.get(path.posix.basename(file)) ?? file}`;
    });
    const rollouts = parseLsofRollouts(named.join('\n'), isSide);
    const codex: CodexProcess[] = [];
    for (const p of procs) {
        const parsed = parseCodexCommand(p.command);
        if (!parsed) continue;
        const rollout = rollouts.get(p.pid);
        codex.push({ ...parsed, paneId: remoteAddress(machine, parsed.paneId), started: remoteNow - p.age, ...(rollout ? { rollout } : {}) });
    }
    return { skew: remoteNow - localNow, home, codex, files, claude };
}

/** The listing a look gives, as a folder tree for CodexSessionFinder. */
export function lookFiles(look: () => MachineLook | null, meta: (file: string) => Rollout | null | undefined): RolloutFiles {
    return {
        join: (...parts) => path.posix.join(...parts),
        list: dir => {
            const prefix = dir.endsWith('/') ? dir : `${dir}/`;
            const out = new Set<string>();
            for (const file of look()?.files.keys() ?? []) if (file.startsWith(prefix)) out.add(file.slice(prefix.length).split('/')[0]);
            return [...out];
        },
        stat: file => look()?.files.get(file) ?? null,
        meta,
    };
}

/**
 * Copies a growing text file from a machine to a local one, whole lines
 * only, from where the copy ends. A file shorter than its copy was replaced:
 * it is copied again from the top.
 */
export async function syncCopy(exec: MachineExec, machine: string, remote: string, local: string): Promise<void> {
    fs.mkdirSync(path.dirname(local), { recursive: true });
    for (let round = 0; round < 16; round++) {
        let have = 0;
        try {
            have = fs.statSync(local).size;
        } catch {
            /* none yet */
        }
        const line = `f=${shq(remote)}; s=$(wc -c < "$f") || exit 3; echo $s; tail -c +${have + 1} "$f" | head -c ${CHUNK}`;
        const r = await exec(machine, line, 30);
        if (r.code !== 0) throw new Error(`copy of ${remote} failed (${r.code})`);
        const nl = r.stdout.indexOf(0x0a);
        const size = Number(r.stdout.subarray(0, nl).toString('utf8').trim());
        if (nl < 0 || !Number.isFinite(size)) throw new Error(`copy of ${remote}: no size`);
        if (size < have) {
            fs.writeFileSync(local, '');
            continue;
        }
        const data = r.stdout.subarray(nl + 1);
        const end = data.lastIndexOf(0x0a);
        if (end >= 0) fs.appendFileSync(local, data.subarray(0, end + 1));
        else if (have === 0) fs.writeFileSync(local, '');
        // Caught up, or the rest is a line still being written.
        if (data.length < CHUNK || end < 0) return;
    }
}

/** Where a remote transcript is copied to. */
export function mirrorPath(dir: string, machine: string, remote: string): string {
    const hash = crypto.createHash('sha1').update(remote).digest('hex').slice(0, 12);
    const safe = machine.replace(/[^\w.-]/g, '_');
    return path.join(dir, safe, `${hash}-${path.posix.basename(remote)}`);
}

/** One machine hc is connected to. */
export class RemoteMachine {
    private look: MachineLook | null = null;
    private lookedAt = 0;
    private looking: Promise<void> | null = null;
    /** Whether the last look failed: hc can't run a program there (Windows, or an hc too old). */
    unreadable = false;
    /** Each rollout's first line once read; null when it can't be. */
    private metas = new Map<string, Rollout | null>();
    private metaAsked = new Set<string>();
    private paths = new Map<string, { file: string | null; at: number }>();
    private syncs = new Map<string, { at: number; run: Promise<void> | null }>();
    readonly codex: CodexSessionFinder;

    constructor(
        readonly name: string,
        private readonly exec: MachineExec,
        private readonly mirrorDir: string,
        private readonly now = () => Date.now()
    ) {
        const files = lookFiles(
            () => this.look,
            file => this.meta(file)
        );
        this.codex = new CodexSessionFinder(
            '',
            () => this.now() + (this.look?.skew ?? 0),
            () => this.look?.codex ?? [],
            () => null,
            {
                ...files,
                // The finder joins its home in: the machine's, once known.
                join: (...parts) => (parts[0] === '' ? path.posix.join(this.look?.home || '/', ...parts.slice(1)) : path.posix.join(...parts)),
            }
        );
    }

    get home(): string | null {
        return this.look?.home || null;
    }

    get looked(): boolean {
        return !!this.look;
    }

    claudeSession(pid: number): ClaudeRemoteSession | null {
        return this.look?.claude.get(pid) ?? null;
    }

    /** Looks at the machine again when the last look is a few seconds old. */
    refresh(claudePids: number[] = []): Promise<void> {
        const t = this.now();
        if (this.looking) return this.looking;
        if (t - this.lookedAt < LOOK_TTL_MS) return Promise.resolve();
        this.lookedAt = t;
        this.looking = this.exec(this.name, lookScript(claudePids), 15)
            .then(r => {
                const text = r.stdout.toString('utf8');
                if (!/^now \d+/m.test(text)) throw new Error('no answer');
                this.look = parseLook(text, this.name, this.now(), file => !!this.meta(file)?.side);
                this.unreadable = false;
                return this.readMetas();
            })
            .catch(() => {
                this.unreadable = true;
            })
            .finally(() => (this.looking = null));
        return this.looking;
    }

    private meta(file: string): Rollout | null | undefined {
        if (this.metas.has(file)) return this.metas.get(file)!;
        this.metaAsked.add(file);
        return undefined;
    }

    /** Reads the first line of rollouts the finder asked about, and of those the Codex processes have open. */
    private async readMetas(): Promise<void> {
        const want = new Set([...this.metaAsked, ...(this.look?.codex ?? []).map(p => p.rollout).filter((f): f is string => !!f)]);
        this.metaAsked.clear();
        // Newest first: those are the ones a pane is waiting for.
        const list = [...want].filter(f => !this.metas.has(f)).sort((a, b) => path.posix.basename(b).localeCompare(path.posix.basename(a)));
        let got = 0;
        for (const file of list.slice(0, 24)) {
            try {
                const r = await this.exec(this.name, `head -n 1 ${shq(file)}`, 15);
                const text = r.stdout.toString('utf8');
                // Codex writes the first line in pieces: one not yet whole is asked for again.
                if (r.code !== 0 || !text.endsWith('\n')) continue;
                this.metas.set(file, parseRolloutMeta(text.slice(0, -1)));
                got++;
            } catch {
                return;
            }
        }
        if (this.metas.size > 4_000) this.metas.clear();
        // The processes' open rollouts were left out while their first lines were unknown.
        if (got && this.look) this.lookedAt = 0;
    }

    /** The path of an agent session's transcript on the machine, or null when it has none. */
    async transcriptPath(agent: string, sessionId: string, claudeDir?: string | null): Promise<string | null> {
        if (!/^[0-9a-fA-F-]{1,80}$/.test(sessionId)) return null;
        const key = `${agent}:${sessionId}`;
        const known = this.paths.get(key);
        if (known && this.now() - known.at < PATH_TTL_MS && (known.file || this.now() - known.at < 10_000)) return known.file;
        let line: string;
        if (agent === 'codex') {
            line = `find "$HOME/.codex/sessions" -type f \\( -name 'rollout-*-${sessionId}.jsonl' -o -name 'rollout-*-${sessionId}_*' -o -name 'rollout-*_${sessionId}.jsonl' \\) 2>/dev/null`;
        } else if (agent === 'claude') {
            const dirs = [claudeDir ? shq(claudeDir) : '', '"${CLAUDE_CONFIG_DIR:-$HOME/.claude}"', '"$HOME/.claude"'].filter(Boolean).join(' ');
            line = `for c in ${dirs}; do ls "$c"/projects/*/${sessionId}.jsonl 2>/dev/null; done`;
        } else return null;
        // The one written last.
        const r = await this.exec(this.name, `set -- $(${line}); [ $# -gt 0 ] && ls -t "$@" 2>/dev/null | head -n 1 | sed 's/^/N /'`, 20);
        const newest = /^N (.+)$/m.exec(r.stdout.toString('utf8'))?.[1] ?? null;
        const file = newest && newest.endsWith('.jsonl') && newest.includes(sessionId) ? newest : null;
        this.paths.set(key, { file, at: this.now() });
        return file;
    }

    /**
     * The local copy of a transcript on the machine, brought up to date
     * (at most every SYNC_MS); null when the session has no file there.
     */
    async mirror(agent: string, sessionId: string, claudeDir?: string | null): Promise<string | null> {
        const remote = await this.transcriptPath(agent, sessionId, claudeDir);
        if (!remote) return null;
        const local = mirrorPath(this.mirrorDir, this.name, remote);
        const s = this.syncs.get(local) ?? { at: 0, run: null };
        this.syncs.set(local, s);
        if (!s.run && this.now() - s.at >= SYNC_MS) {
            s.at = this.now();
            s.run = syncCopy(this.exec, this.name, remote, local)
                .catch(() => {})
                .finally(() => (s.run = null));
        }
        if (s.run) await s.run;
        return fs.existsSync(local) ? local : null;
    }
}
