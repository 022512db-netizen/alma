/**
 * A board's GitHub or Gitea issues (docs/board.md, "Issues").
 *
 * Everything goes through the person's own logged-in CLI — `gh` for GitHub
 * (github.com and the Enterprise hosts in gh's hosts.yml), `gt` (Gitea's
 * official CLI, for Gitea 28 and newer) or else `tea` for Gitea — so Alma keeps no
 * token. The repo is the board folder's git remote, read from .git/config.
 * server-go/internal/board/issues.go is the same, rule for rule.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { spawn } from 'child_process';
import { createHash } from 'crypto';

export type IssueProvider = 'github' | 'gitea';

/** A repo whose issues a board can follow. */
export interface IssueRemote {
    provider: IssueProvider;
    /** Lower-case host, with its port when the remote's https URL has one. */
    host: string;
    /** owner/repo */
    repo: string;
}

/** A board's issue sync (shared in the project file): on while it is there. */
export interface IssueSync extends IssueRemote {
    /** Only issues with this label are taken. */
    label?: string;
    /** false: a card reaching Done leaves its issue open (closing is the default). */
    close?: boolean;
    /** Issue numbers whose cards were deleted: never taken again. */
    skip?: number[];
}

/** The issue a card stands for (shared in the project file). */
export interface IssueRef extends IssueRemote {
    number: number;
    url: string;
    /** issueSig of the title and body the card last took from the issue: a card that differs was edited here, and keeps its edit. */
    sig: string;
    /** The issue is closed (Alma closed it, or saw it closed). */
    closed?: boolean;
}

export interface RemoteIssue {
    number: number;
    title: string;
    body: string;
    url: string;
    open: boolean;
}

export interface CliResult {
    code: number;
    stdout: string;
    stderr: string;
    /** The command is not on this computer. */
    missing?: boolean;
    timedOut?: boolean;
}

export type CliRunner = (cmd: string, args: string[], opts: { cwd?: string }) => Promise<CliResult>;

export const ISSUE_SYNC_MS = 3 * 60_000;
export const ISSUE_LIST_LIMIT = 100;
/** Linked cards missing from the open list looked up one by one in a sync, at most. */
export const ISSUE_VIEW_MAX = 10;
export const ISSUE_SKIP_MAX = 500;
const LABEL_MAX = 100;
const SUMMARY_REPLY_MAX = 1000;
const CLI_TIMEOUT_MS = 60_000;
const CLI_OUTPUT_MAX = 8 * 1024 * 1024;

// ── The repo ────────────────────────────────────────────────────

/** host and owner/repo of a git remote URL (https, ssh:// or scp-like git@host:owner/repo); null for anything else. */
export function parseRemoteUrl(raw: string): { host: string; repo: string } | null {
    const s = raw.trim();
    let host: string;
    let rest: string;
    const url = /^([a-z][a-z0-9+.-]*):\/\/(?:[^@/]*@)?([^/:]+)(?::(\d+))?\/(.+)$/i.exec(s);
    if (url) {
        const scheme = url[1].toLowerCase();
        if (scheme !== 'https' && scheme !== 'http' && scheme !== 'ssh' && scheme !== 'git+ssh' && scheme !== 'git') return null;
        // An ssh port is not the web's.
        host = url[3] && (scheme === 'https' || scheme === 'http') ? `${url[2]}:${url[3]}` : url[2];
        rest = url[4];
    } else {
        const scp = /^(?:[^@/]+@)?([^:/]+):(?!\/)(.+)$/.exec(s);
        // C:/repo is a Windows folder, not a host.
        if (!scp || scp[1].length < 2) return null;
        host = scp[1];
        rest = scp[2];
    }
    const parts = rest
        .replace(/\/+$/, '')
        .replace(/\.git$/i, '')
        .split('/')
        .filter(Boolean);
    if (parts.length < 2) return null;
    const repo = `${parts[parts.length - 2]}/${parts[parts.length - 1]}`;
    if (/\s/.test(repo) || /\s/.test(host)) return null;
    return { host: host.toLowerCase(), repo };
}

/** The git config file of the repo `dir` is in (a worktree's is its main checkout's); null outside one. */
export function gitConfigFile(dir: string): string | null {
    let d = dir;
    for (let i = 0; i < 64; i++) {
        const dot = path.join(d, '.git');
        let st: fs.Stats | null = null;
        try {
            st = fs.statSync(dot);
        } catch {
            st = null;
        }
        if (st?.isDirectory()) return path.join(dot, 'config');
        if (st?.isFile()) {
            try {
                const m = /^gitdir:\s*(.+?)\s*$/m.exec(fs.readFileSync(dot, 'utf8'));
                if (!m) return null;
                const gitDir = path.resolve(d, m[1]);
                let common = gitDir;
                try {
                    common = path.resolve(gitDir, fs.readFileSync(path.join(gitDir, 'commondir'), 'utf8').trim());
                } catch {
                    // Not a worktree: its own git dir.
                }
                return path.join(common, 'config');
            } catch {
                return null;
            }
        }
        const up = path.dirname(d);
        if (up === d) break;
        d = up;
    }
    return null;
}

/** The remotes' URLs in a git config's text, by remote name, in order. */
export function configRemotes(text: string): [string, string][] {
    const out: [string, string][] = [];
    let remote: string | null = null;
    for (const line of text.split(/\r?\n/)) {
        const section = /^\s*\[\s*([^\]\s"]+)(?:\s+"([^"]*)")?\s*\]/.exec(line);
        if (section) {
            remote = section[1].toLowerCase() === 'remote' && section[2] !== undefined ? section[2] : null;
            continue;
        }
        if (remote === null) continue;
        const kv = /^\s*url\s*=\s*(.*?)\s*$/i.exec(line);
        if (kv && !out.some(([name]) => name === remote)) out.push([remote, kv[1].replace(/^"(.*)"$/, '$1')]);
    }
    return out;
}

/** The remote a board's issues are on: `upstream` (a fork's issues live there), else `origin`, else the first. */
export function gitRemote(dir: string): { host: string; repo: string } | null {
    const file = gitConfigFile(dir);
    if (!file) return null;
    let text: string;
    try {
        text = fs.readFileSync(file, 'utf8');
    } catch {
        return null;
    }
    const remotes = configRemotes(text);
    const pick = remotes.find(([n]) => n === 'upstream') ?? remotes.find(([n]) => n === 'origin') ?? remotes[0];
    return pick ? parseRemoteUrl(pick[1]) : null;
}

/** `host` is named in a CLI's config text (a hosts.yml key, a login's url): only host names are looked for, nothing is kept. */
export function hostListed(text: string, host: string): boolean {
    const t = text.toLowerCase();
    const h = host.toLowerCase();
    const edge = (c: string | undefined) => c === undefined || !/[a-z0-9.-]/.test(c);
    for (let i = t.indexOf(h); i >= 0; i = t.indexOf(h, i + 1)) {
        if (edge(t[i - 1]) && edge(t[i + h.length])) return true;
    }
    return false;
}

export interface CliEnv {
    env: Record<string, string | undefined>;
    home: string;
    platform: string;
}

const appData = (e: CliEnv) => e.env.APPDATA || e.env.AppData;

const hostEnv = (): CliEnv => ({ env: process.env, home: os.homedir(), platform: process.platform });

/** gh's hosts.yml (the GitHub hosts it is logged in to). */
export function ghHostsFiles(e: CliEnv): string[] {
    if (e.env.GH_CONFIG_DIR) return [path.join(e.env.GH_CONFIG_DIR, 'hosts.yml')];
    const files: string[] = [];
    if (e.env.XDG_CONFIG_HOME) files.push(path.join(e.env.XDG_CONFIG_HOME, 'gh', 'hosts.yml'));
    if (e.platform === 'win32' && appData(e)) files.push(path.join(appData(e)!, 'GitHub CLI', 'hosts.yml'));
    files.push(path.join(e.home, '.config', 'gh', 'hosts.yml'));
    return files;
}

/** gt's and tea's config files (the Gitea hosts they are logged in to). */
export function giteaConfigFiles(e: CliEnv): string[] {
    const dirs: string[] = [];
    if (e.env.GITEA_CLI_CONFIG_DIR) dirs.push(e.env.GITEA_CLI_CONFIG_DIR);
    if (e.env.XDG_CONFIG_HOME) dirs.push(path.join(e.env.XDG_CONFIG_HOME, 'gitea-cli'));
    dirs.push(path.join(e.home, '.config', 'gitea-cli'));
    dirs.push(path.join(e.home, 'Library', 'Application Support', 'gitea-cli'));
    if (e.platform === 'win32' && appData(e)) dirs.push(path.join(appData(e)!, 'gitea-cli'));
    const files = dirs.flatMap(d => [path.join(d, 'hosts.yml'), path.join(d, 'config.yml')]);
    if (e.env.XDG_CONFIG_HOME) files.push(path.join(e.env.XDG_CONFIG_HOME, 'tea', 'config.yml'));
    files.push(path.join(e.home, '.config', 'tea', 'config.yml'));
    files.push(path.join(e.home, 'Library', 'Application Support', 'tea', 'config.yml'));
    if (e.platform === 'win32' && appData(e)) files.push(path.join(appData(e)!, 'tea', 'config.yml'));
    files.push(path.join(e.home, '.tea', 'tea.yml'));
    return files;
}

function listedIn(files: string[], host: string): boolean {
    for (const f of files) {
        try {
            if (hostListed(fs.readFileSync(f, 'utf8'), host)) return true;
        } catch {
            // No such file.
        }
    }
    return false;
}

/** Whose issues a host has: GitHub (github.com, a host gh knows, or one named for it), Gitea (a host gt or tea knows, or one named for Gitea, Forgejo or Codeberg); null for neither. */
export function providerOf(host: string, e: CliEnv = hostEnv()): IssueProvider | null {
    const h = host.toLowerCase();
    const name = h.replace(/:\d+$/, '');
    if (name === 'github.com') return 'github';
    if (listedIn(ghHostsFiles(e), name)) return 'github';
    if (listedIn(giteaConfigFiles(e), h)) return 'gitea';
    if (/gitea|forgejo|codeberg/.test(name)) return 'gitea';
    if (/(^|[.-])github([.-]|$)/.test(name)) return 'github';
    return null;
}

/** The issues `dir`'s repo has, when its remote is on GitHub or Gitea. */
export function issueRemote(dir: string | null | undefined, e: CliEnv = hostEnv()): IssueRemote | null {
    if (!dir) return null;
    const r = gitRemote(dir);
    if (!r) return null;
    const provider = providerOf(r.host, e);
    return provider ? { provider, host: r.host, repo: r.repo } : null;
}

// ── Cards and issues ────────────────────────────────────────────

/** An issue's key: the same on every computer. */
export const issueKey = (r: { host: string; repo: string; number: number }) => `${r.host.toLowerCase()}/${r.repo.toLowerCase()}#${r.number}`;

export const sameRepo = (a: { host: string; repo: string } | undefined, b: { host: string; repo: string } | undefined) =>
    !!a && !!b && a.host.toLowerCase() === b.host.toLowerCase() && a.repo.toLowerCase() === b.repo.toLowerCase();

/** What a card took from its issue, as a short hash. */
export const issueSig = (title: string, body: string) => createHash('sha256').update(`${title}\n${body}`).digest('hex').slice(0, 16);

/** The id of the card an issue makes on a board: two teammates importing it make the same card. */
export function issueCardId(boardId: string, key: string): string {
    const n = createHash('sha256').update(`${boardId}|${key}`).digest().readUInt32BE(0);
    return `c_${n.toString(36).padStart(6, '0').slice(-6)}`;
}

const PR_RE = /https?:\/\/[^\s<>()[\]"'`]+\/pulls?\/\d+/;

/** The comment a card reaching Done leaves on its issue: where it was done, its chat's last words, and a pull request they link. */
export function issueSummary(boardName: string, lastReply: string | undefined): string {
    const lines = [`Done in Alma (board "${boardName}").`];
    const reply = (lastReply ?? '').trim();
    if (reply) lines.push('', reply.length > SUMMARY_REPLY_MAX ? `${reply.slice(0, SUMMARY_REPLY_MAX - 1)}…` : reply);
    const pr = PR_RE.exec(reply)?.[0];
    if (pr) lines.push('', `PR: ${pr}`);
    return lines.join('\n');
}

/** A board's `issues` as a project file or a client has it; undefined when it is not one. */
export function issueSyncFrom(v: unknown): IssueSync | undefined {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return undefined;
    const o = v as Record<string, unknown>;
    const remote = remoteFrom(o);
    if (!remote) return undefined;
    const out: IssueSync = { ...remote };
    if (typeof o.label === 'string' && o.label.trim()) out.label = o.label.trim().slice(0, LABEL_MAX);
    if (o.close === false) out.close = false;
    if (Array.isArray(o.skip)) {
        const skip = [...new Set(o.skip.filter((n): n is number => typeof n === 'number' && Number.isInteger(n) && n > 0))].sort((a, b) => a - b);
        if (skip.length) out.skip = skip.slice(-ISSUE_SKIP_MAX);
    }
    return out;
}

/** A card's `issue` as a project file has it; undefined when it is not one. */
export function issueRefFrom(v: unknown): IssueRef | undefined {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return undefined;
    const o = v as Record<string, unknown>;
    const remote = remoteFrom(o);
    if (!remote || typeof o.number !== 'number' || !Number.isInteger(o.number) || o.number <= 0) return undefined;
    const ref: IssueRef = { ...remote, number: o.number, url: typeof o.url === 'string' ? o.url : '', sig: typeof o.sig === 'string' ? o.sig : '' };
    if (o.closed === true) ref.closed = true;
    return ref;
}

function remoteFrom(o: Record<string, unknown>): IssueRemote | undefined {
    const { provider, host, repo } = o;
    if (provider !== 'github' && provider !== 'gitea') return undefined;
    if (typeof host !== 'string' || !host.trim() || /\s/.test(host)) return undefined;
    if (typeof repo !== 'string' || !/^[^/\s]+\/[^/\s]+$/.test(repo)) return undefined;
    return { provider, host: host.toLowerCase(), repo };
}

/** Two values the same as JSON with sorted keys (the shape the project file keeps). */
export function sameJson(a: unknown, b: unknown): boolean {
    const canon = (v: unknown): unknown => {
        if (Array.isArray(v)) return v.map(canon);
        if (v && typeof v === 'object') {
            const o = v as Record<string, unknown>;
            return Object.fromEntries(
                Object.keys(o)
                    .filter(k => o[k] !== undefined)
                    .sort()
                    .map(k => [k, canon(o[k])])
            );
        }
        return v;
    };
    return JSON.stringify(canon(a)) === JSON.stringify(canon(b));
}

// ── The CLIs ────────────────────────────────────────────────────

/** PATH with the folders CLIs are installed in, which an app started from the Dock or Finder does not have. */
export function cliPath(e: CliEnv = hostEnv()): string {
    const sep = e.platform === 'win32' ? ';' : ':';
    const have = (e.env.PATH ?? e.env.Path ?? '').split(sep).filter(Boolean);
    if (e.platform === 'win32') return have.join(sep);
    const extra = ['/opt/homebrew/bin', '/usr/local/bin', '/home/linuxbrew/.linuxbrew/bin', path.join(e.home, '.local', 'bin'), path.join(e.home, 'go', 'bin'), path.join(e.home, 'bin'), '/usr/bin', '/bin'];
    return [...have, ...extra.filter(d => !have.includes(d))].join(sep);
}

/** Runs a CLI without a shell: its output (capped), how it ended, and whether it is installed. */
export const runCli: CliRunner = (cmd, args, opts) =>
    new Promise(resolve => {
        const env: NodeJS.ProcessEnv = { ...process.env, PATH: cliPath(), GH_PROMPT_DISABLED: '1', GH_NO_UPDATE_NOTIFIER: '1', NO_COLOR: '1', GIT_TERMINAL_PROMPT: '0', TERM: 'dumb' };
        let out = '';
        let err = '';
        let done = false;
        let timedOut = false;
        const finish = (r: CliResult) => {
            if (done) return;
            done = true;
            clearTimeout(timer);
            resolve(r);
        };
        let child: ReturnType<typeof spawn>;
        try {
            child = spawn(cmd, args, { cwd: opts.cwd && isDir(opts.cwd) ? opts.cwd : undefined, env, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
        } catch (e) {
            const code = (e as NodeJS.ErrnoException).code;
            resolve({ code: -1, stdout: '', stderr: e instanceof Error ? e.message : String(e), missing: code === 'ENOENT' });
            return;
        }
        const timer = setTimeout(() => {
            timedOut = true;
            child.kill();
        }, CLI_TIMEOUT_MS);
        timer.unref?.();
        child.stdout?.on('data', (d: Buffer) => {
            if (out.length < CLI_OUTPUT_MAX) out += d.toString('utf8');
        });
        child.stderr?.on('data', (d: Buffer) => {
            if (err.length < CLI_OUTPUT_MAX) err += d.toString('utf8');
        });
        child.on('error', e => finish({ code: -1, stdout: out, stderr: e.message, missing: (e as NodeJS.ErrnoException).code === 'ENOENT' }));
        child.on('close', code => finish({ code: code ?? -1, stdout: out, stderr: err, ...(timedOut ? { timedOut: true } : {}) }));
    });

function isDir(p: string): boolean {
    try {
        return fs.statSync(p).isDirectory();
    } catch {
        return false;
    }
}

type Cli = 'gh' | 'gt' | 'tea';

const firstLine = (s: string) =>
    s
        .split(/\r?\n/)
        .map(l => l.trim())
        .find(Boolean) ?? '';

/** What went wrong with a CLI call, said with the command that fixes it. */
export function cliProblem(cli: Cli, host: string, verb: string, r: CliResult): string {
    const web = `https://${host}`;
    if (r.missing) {
        return cli === 'gh'
            ? 'GitHub CLI `gh` is not installed: get it from https://cli.github.com, then run `gh auth login`'
            : `no Gitea CLI is installed: get \`gt\` from https://gitea.com/gitea/cli, then run \`gt auth login --host ${web}\``;
    }
    if (r.timedOut) return `\`${cli}\` did not answer in ${CLI_TIMEOUT_MS / 1000} s`;
    const text = `${r.stderr}\n${r.stdout}`;
    if ((cli !== 'tea' && r.code === 4) || /not logged in|auth login|authenticat|unauthori[sz]ed|\b401\b|bad credentials|no login|login add|token/i.test(text)) {
        if (cli === 'gh') return `\`gh\` is not logged in to ${host}: run \`gh auth login --hostname ${host.replace(/:\d+$/, '')}\``;
        if (cli === 'gt') return `\`gt\` is not logged in to ${host}: run \`gt auth login --host ${web}\``;
        return `\`tea\` has no login for ${host}: run \`tea login add --url ${web}\``;
    }
    if (/rate limit|\b429\b/i.test(text)) return `${host}'s rate limit was reached; Alma tries again in a few minutes`;
    const line = firstLine(r.stderr) || firstLine(r.stdout) || `exit code ${r.code}`;
    return `\`${cli} ${verb}\` failed: ${line.length > 200 ? `${line.slice(0, 199)}…` : line}`;
}

/** The repo as each CLI's --repo takes it. */
function repoArg(cli: Cli, r: IssueRemote): string {
    if (cli === 'tea') return r.repo;
    if (cli === 'gh') return r.host === 'github.com' ? r.repo : `${r.host}/${r.repo}`;
    return `${r.host}/${r.repo}`;
}

function parseIssues(cli: Cli, stdout: string): RemoteIssue[] | null {
    let raw: unknown;
    try {
        raw = JSON.parse(stdout.trim() || '[]');
    } catch {
        return null;
    }
    const list = Array.isArray(raw) ? raw : [raw];
    const out: RemoteIssue[] = [];
    for (const x of list) {
        const i = issueFrom(cli, x);
        if (i) out.push(i);
    }
    return out;
}

function issueFrom(cli: Cli, x: unknown): RemoteIssue | null {
    if (!x || typeof x !== 'object' || Array.isArray(x)) return null;
    const o = x as Record<string, unknown>;
    // tea's JSON is all strings: {"index": "12", …}.
    const n = Number(cli === 'tea' ? (o.index ?? o.number) : o.number);
    if (!Number.isInteger(n) || n <= 0) return null;
    const str = (v: unknown) => (typeof v === 'string' ? v : '');
    return { number: n, title: str(o.title), body: str(o.body), url: str(o.url), open: str(o.state).toLowerCase() === 'open' };
}

/** A board's issues through the CLI its host takes; every call answers its result or an error to show. */
export class IssueCli {
    /** gt answered as Gitea's CLI (the name is Graphite's too). */
    private gtIsGitea = false;

    constructor(private readonly run: CliRunner) {}

    /** The Gitea CLI on this computer: gt when it answers as Gitea's, else tea. */
    giteaCli(cwd?: string): Promise<'gt' | 'tea'> {
        return this.cli('gitea', cwd) as Promise<'gt' | 'tea'>;
    }

    private async cli(provider: IssueProvider, cwd?: string): Promise<Cli> {
        if (provider === 'github') return 'gh';
        if (this.gtIsGitea) return 'gt';
        const r = await this.run('gt', ['issue', '--help'], { cwd });
        if (!r.missing && r.code === 0 && /gitea/i.test(`${r.stdout}${r.stderr}`)) {
            this.gtIsGitea = true;
            return 'gt';
        }
        return 'tea';
    }

    /** The repo's issues in `state` (open or closed), newest first, at most ISSUE_LIST_LIMIT. */
    async list(r: IssueRemote, opts: { state: 'open' | 'closed'; label?: string; cwd?: string }): Promise<{ issues: RemoteIssue[] } | { error: string }> {
        const cli = await this.cli(r.provider, opts.cwd);
        const args =
            cli === 'tea'
                ? ['issues', 'list', '--repo', repoArg(cli, r), '--state', opts.state, '--limit', String(ISSUE_LIST_LIMIT), '--fields', 'index,title,body,state,url', '--output', 'json']
                : ['issue', 'list', '--repo', repoArg(cli, r), '--state', opts.state, '--limit', String(ISSUE_LIST_LIMIT), '--json', 'number,title,body,url,state'];
        if (opts.label) args.push(cli === 'tea' ? '--labels' : '--label', opts.label);
        const res = await this.run(cli, args, { cwd: opts.cwd });
        if (res.missing || res.code !== 0) return { error: cliProblem(cli, r.host, 'issue list', res) };
        const issues = parseIssues(cli, res.stdout);
        if (!issues) return { error: `\`${cli} issue list\` answered something that is not JSON` };
        return { issues };
    }

    /**
     * What became of issues missing from the open list: gh and gt look each up
     * (at most ISSUE_VIEW_MAX); tea, which has no JSON for one issue, lists the
     * recently closed. An issue it cannot tell about is left out.
     */
    async check(r: IssueRemote, numbers: number[], cwd?: string): Promise<{ issues: RemoteIssue[] } | { error: string }> {
        if (!numbers.length) return { issues: [] };
        const cli = await this.cli(r.provider, cwd);
        if (cli === 'tea') {
            const closed = await this.list(r, { state: 'closed', cwd });
            if ('error' in closed) return closed;
            const want = new Set(numbers);
            return { issues: closed.issues.filter(i => want.has(i.number)) };
        }
        const issues: RemoteIssue[] = [];
        for (const n of numbers.slice(0, ISSUE_VIEW_MAX)) {
            const res = await this.run(cli, ['issue', 'view', String(n), '--repo', repoArg(cli, r), '--json', 'number,title,body,url,state'], { cwd });
            if (res.missing || res.code !== 0) {
                // One gone (deleted, moved) is not the board's problem; a CLI that cannot answer is.
                if (/not found|could not resolve|\b404\b|no such issue/i.test(`${res.stderr}${res.stdout}`)) continue;
                return { error: cliProblem(cli, r.host, 'issue view', res) };
            }
            const got = parseIssues(cli, res.stdout)?.[0];
            if (got) issues.push(got);
        }
        return { issues };
    }

    /** Leaves `comment` on the issue and closes it (one already closed is left as it is). */
    async close(r: IssueRemote, n: number, comment: string, cwd?: string): Promise<{ ok: true } | { error: string }> {
        const cli = await this.cli(r.provider, cwd);
        const done = (res: CliResult) => res.code === 0 || /already closed/i.test(`${res.stderr}${res.stdout}`);
        if (cli === 'tea') {
            const said = await this.run('tea', ['comment', String(n), comment, '--repo', repoArg(cli, r)], { cwd });
            if (said.missing || said.code !== 0) return { error: cliProblem(cli, r.host, 'comment', said) };
            const res = await this.run('tea', ['issues', 'close', String(n), '--repo', repoArg(cli, r)], { cwd });
            return done(res) && !res.missing ? { ok: true } : { error: cliProblem(cli, r.host, 'issues close', res) };
        }
        const res = await this.run(cli, ['issue', 'close', String(n), '--repo', repoArg(cli, r), '--comment', comment], { cwd });
        return done(res) && !res.missing ? { ok: true } : { error: cliProblem(cli, r.host, 'issue close', res) };
    }

    /** Opens an issue: its number and address. */
    async create(r: IssueRemote, title: string, body: string, label: string | undefined, cwd?: string): Promise<{ number: number; url: string } | { error: string }> {
        const cli = await this.cli(r.provider, cwd);
        const args =
            cli === 'tea'
                ? ['issues', 'create', '--repo', repoArg(cli, r), '--title', title, '--description', body]
                : ['issue', 'create', '--repo', repoArg(cli, r), '--title', title, '--body', body];
        if (label) args.push(cli === 'tea' ? '--labels' : '--label', label);
        const res = await this.run(cli, args, { cwd });
        if (res.missing || res.code !== 0) return { error: cliProblem(cli, r.host, cli === 'tea' ? 'issues create' : 'issue create', res) };
        const text = `${res.stdout}\n${res.stderr}`;
        const url = /https?:\/\/\S+?\/issues\/(\d+)/.exec(text);
        if (url) return { number: Number(url[1]), url: url[0] };
        const num = /#(\d+)/.exec(text);
        if (num) return { number: Number(num[1]), url: `https://${r.host}/${r.repo}/issues/${num[1]}` };
        return { error: `\`${cli}\` opened the issue but did not say its number` };
    }
}
