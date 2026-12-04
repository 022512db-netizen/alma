// Which agents a new herdr tab can start on this computer: the kinds whose
// command a terminal here would find. The New Tab menus (desktop, iOS,
// Android) list only these, so pi, omp, Amp or Devin don't show for
// someone who never installed them (Discord: flyingcrp).
//
// herdr types the agent's command into the user's shell, so the shell's
// own PATH is the one that counts: a login + interactive shell answers
// `command -v` for each (nvm, asdf, mise and the like set PATH in the
// rc files). The usual install folders are looked in directly as well, in
// case that shell is slow or prints its way past the timeout. Nothing found
// at all is "unknown" (null), and the menus then list every kind as before.

import { execFile } from 'child_process';
import { accessSync, constants, existsSync } from 'fs';
import os from 'os';
import path from 'path';
import { augmentedAcpPath, defaultAgyBinaryPath } from '../acp-launch';

/** Every kind a herdr tab can start, in menu order (desktop-native herdr.AgentKinds). */
export const HERDR_AGENT_KINDS = ['claude', 'codex', 'pi', 'omp', 'amp', 'opencode', 'devin', 'agy'] as const;

const TTL_MS = 60_000;
const SHELL_TIMEOUT_MS = 6_000;
const MARK = '@@alma-agent:';

function executable(file: string): boolean {
    try {
        accessSync(file, process.platform === 'win32' ? constants.F_OK : constants.X_OK);
        return true;
    } catch {
        return false;
    }
}

/** The kinds found in PATH (with the usual install folders) without a shell. */
export function agentsOnPath(pathValue: string = augmentedAcpPath().value, platform: NodeJS.Platform = process.platform): Set<string> {
    const dirs = pathValue.split(path.delimiter).filter(Boolean);
    const exts = platform === 'win32' ? ['.exe', '.cmd', '.bat', '.ps1', ''] : [''];
    const found = new Set<string>();
    for (const kind of HERDR_AGENT_KINDS) {
        if (dirs.some(d => exts.some(e => executable(path.join(d, kind + e))))) found.add(kind);
    }
    if (!found.has('agy') && existsSync(defaultAgyBinaryPath())) found.add('agy');
    return found;
}

/** The kinds in the `command -v` answer of the script {@link shellProbeScript} ran. */
export function parseShellProbe(stdout: string): Set<string> {
    const found = new Set<string>();
    for (const line of stdout.split(/\r?\n/)) {
        const i = line.indexOf(MARK);
        if (i < 0) continue;
        const kind = line.slice(i + MARK.length).trim();
        if ((HERDR_AGENT_KINDS as readonly string[]).includes(kind)) found.add(kind);
    }
    return found;
}

export function shellProbeScript(): string {
    return `for a in ${HERDR_AGENT_KINDS.join(' ')}; do command -v "$a" >/dev/null 2>&1 && printf '${MARK}%s\\n' "$a"; done; exit 0`;
}

function agentsInShell(): Promise<Set<string>> {
    if (process.platform === 'win32') return Promise.resolve(new Set());
    const shell = process.env.SHELL || (process.platform === 'darwin' ? '/bin/zsh' : '/bin/bash');
    return new Promise(resolve => {
        execFile(
            shell,
            ['-ilc', shellProbeScript()],
            { timeout: SHELL_TIMEOUT_MS, cwd: os.homedir(), env: { ...process.env, TERM: 'dumb' }, maxBuffer: 1 << 20 },
            (_err, stdout) => resolve(parseShellProbe(String(stdout ?? ''))),
        );
    });
}

let cached: { at: number; kinds: string[] | null } | null = null;
let pending: Promise<string[] | null> | null = null;

/** The kinds installed here, in menu order; null when none could be found. */
export function installedAgentKinds(now: number = Date.now()): Promise<string[] | null> {
    if (cached && now - cached.at < TTL_MS) return Promise.resolve(cached.kinds);
    if (pending) return pending;
    pending = agentsInShell()
        .then(inShell => {
            const found = new Set([...agentsOnPath(), ...inShell]);
            const kinds = HERDR_AGENT_KINDS.filter(k => found.has(k));
            cached = { at: Date.now(), kinds: kinds.length > 0 ? kinds : null };
            return cached.kinds;
        })
        .finally(() => {
            pending = null;
        });
    return pending;
}
