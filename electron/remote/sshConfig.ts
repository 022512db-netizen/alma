import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/**
 * A concrete Host alias from the user's ~/.ssh/config.
 *
 * Only non-pattern aliases are surfaced (no `*` / `?` / negations) — these are
 * the entries a user can actually type as `ssh <alias>`, which is exactly what
 * Alma passes to the system ssh binary. Everything else (ProxyJump, IdentityFile,
 * ControlMaster the user configured themselves, etc.) is honored implicitly
 * because we invoke the real `ssh`, we never re-implement its config.
 */
export interface SshConfigHost {
    /** The Host alias — what gets passed to `ssh` */
    alias: string;
    /** Resolved HostName if present (display only) */
    hostname?: string;
    /** Resolved User if present (display only) */
    user?: string;
    /** Resolved Port if present (display only) */
    port?: number;
}

function parseConfigFile(filePath: string, visited: Set<string>, out: Map<string, SshConfigHost>): void {
    if (visited.has(filePath)) return;
    visited.add(filePath);

    let content: string;
    try {
        content = fs.readFileSync(filePath, 'utf8');
    } catch {
        return;
    }

    let currentAliases: string[] = [];

    for (const rawLine of content.split('\n')) {
        const line = rawLine.trim();
        if (!line || line.startsWith('#')) continue;

        // "Key value" or "Key=value"
        const match = line.match(/^(\S+)\s*(?:=\s*|\s+)(.*)$/);
        if (!match) continue;
        const key = match[1].toLowerCase();
        const value = match[2].trim();

        if (key === 'include') {
            // Include supports globs and multiple patterns; keep it simple: expand ~,
            // resolve relative to ~/.ssh, and only follow literal (non-glob) paths.
            for (const token of value.split(/\s+/)) {
                if (/[*?[\]]/.test(token)) continue;
                const expanded = token.startsWith('~') ? path.join(os.homedir(), token.slice(1)) : token;
                const resolved = path.isAbsolute(expanded) ? expanded : path.join(os.homedir(), '.ssh', expanded);
                parseConfigFile(resolved, visited, out);
            }
            continue;
        }

        if (key === 'host') {
            currentAliases = value.split(/\s+/).filter(alias => alias && !/[*?!]/.test(alias));
            for (const alias of currentAliases) {
                if (!out.has(alias)) out.set(alias, { alias });
            }
            continue;
        }

        if (key === 'match') {
            // Match blocks don't define selectable aliases
            currentAliases = [];
            continue;
        }

        if (currentAliases.length === 0) continue;
        for (const alias of currentAliases) {
            const host = out.get(alias);
            if (!host) continue;
            if (key === 'hostname' && !host.hostname) host.hostname = value;
            else if (key === 'user' && !host.user) host.user = value;
            else if (key === 'port' && !host.port) {
                const port = parseInt(value, 10);
                if (!Number.isNaN(port)) host.port = port;
            }
        }
    }
}

/** List concrete Host aliases from ~/.ssh/config (and its literal Includes). */
export function listSshConfigHosts(): SshConfigHost[] {
    const out = new Map<string, SshConfigHost>();
    parseConfigFile(path.join(os.homedir(), '.ssh', 'config'), new Set(), out);
    return Array.from(out.values()).sort((a, b) => a.alias.localeCompare(b.alias));
}

/** POSIX single-quote escaping — safe to embed in any remote shell (sh/bash/zsh/fish accept it). */
export function shq(s: string): string {
    return `'${s.replace(/'/g, `'\\''`)}'`;
}

/**
 * Build the remote-side `cd` expression for a possibly `~`-prefixed path.
 * `cd '~/x'` would NOT expand tilde, so home-relative paths go through "$HOME".
 */
export function remoteCdExpr(remotePath: string): string {
    if (remotePath === '~' || remotePath === '') return 'cd "$HOME"';
    if (remotePath.startsWith('~/')) return `cd "$HOME"/${shq(remotePath.slice(2))}`;
    return `cd ${shq(remotePath)}`;
}
