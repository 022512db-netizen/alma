/**
 * Lead mode for herdr chats (docs/lead.md, "Lead mode"). Alma cannot take
 * tools away from Claude Code or Codex, so a PreToolUse hook asks Alma about
 * each call. The hook is inert in every chat but the ones in lead mode: it
 * looks for this chat's marker file and exits at once when there is none.
 *
 * - `<dir>/panes/<pane>`: one per herdr chat in lead mode, holding the URL
 *   of the Alma that judges its calls.
 * - `<dir>/lead-gate.sh`: the hook, registered once in Claude Code's
 *   settings.json and Codex's hooks.json (PreToolUse). Its decision is
 *   Alma's `/api/lead/gate`; exit 2 with the reason on stderr refuses.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { leadBashDenial, leadBashRefusal } from './core';

/** What a lead's agent may still call: its shell (checked), reading the web, asking, planning, skills. */
const HOOK_ALLOWED = new Set<string>([
    // Claude Code
    'Bash',
    'BashOutput',
    'KillShell',
    'KillBash',
    'Skill',
    'WebSearch',
    'WebFetch',
    'AskUserQuestion',
    'TodoWrite',
    'TaskCreate',
    'TaskUpdate',
    'TaskList',
    'TaskGet',
    'ToolSearch',
    'EnterPlanMode',
    'ExitPlanMode',
    // Codex
    'shell',
    'exec_command',
    'local_shell',
    'web_search',
    'update_plan',
]);
const SHELL_TOOLS = new Set(['Bash', 'shell', 'exec_command', 'local_shell']);

export const GATE_SCRIPT_NAME = 'lead-gate.sh';
/** The hooks' mark in the agents' configs: a hook whose command names it is ours. */
const HOOK_MARK = GATE_SCRIPT_NAME;

/** A pane's marker file name: the pane id with anything but [A-Za-z0-9._-] as `_` (matches the script's `tr`). */
export function paneMarkerName(pane: string): string {
    return Buffer.from(pane, 'utf8')
        .toString('latin1')
        .replace(/[^A-Za-z0-9._-]/g, '_');
}

function shellCommandOf(input: unknown): string {
    const cmd = (input as { command?: unknown; cmd?: unknown } | null)?.command ?? (input as { cmd?: unknown } | null)?.cmd;
    if (typeof cmd === 'string') return cmd;
    if (Array.isArray(cmd) && cmd.every(x => typeof x === 'string')) {
        const a = cmd as string[];
        // Codex runs ["bash", "-lc", "<script>"].
        if (a.length === 3 && /(^|\/)(ba|z)?sh$/.test(a[0]) && /^-l?c$/.test(a[1])) return a[2];
        return a.join(' ');
    }
    return '';
}

/**
 * Why a lead's agent may not make this call, or null when it may. `payload`
 * is the PreToolUse hook's input (`tool_name`, `tool_input`), Claude Code's
 * or Codex's.
 */
export function leadHookRefusal(payload: unknown): string | null {
    const p = (payload && typeof payload === 'object' ? payload : {}) as { tool_name?: unknown; tool_input?: unknown };
    const tool = typeof p.tool_name === 'string' ? p.tool_name : '';
    if (!tool) return null;
    if (SHELL_TOOLS.has(tool)) {
        const why = leadBashRefusal(shellCommandOf(p.tool_input));
        return why ? leadBashDenial(why) : null;
    }
    if (HOOK_ALLOWED.has(tool)) return null;
    return leadBashDenial(`\`${tool}\` is not available to a lead`);
}

/** The hook. `$1` is the agent; Alma's answer is `allow` or `deny` and the reason. */
export function gateScript(dir: string): string {
    const q = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`;
    return `#!/bin/sh
# Alma lead mode (docs/lead.md): a herdr chat in lead mode directs threads
# and does not do the work itself. Written by Alma; inert in every chat
# Alma has not put in lead mode.
p="\${HERDR_PANE_ID:-}"
if [ -z "$p" ] && [ -n "\${HC_TERMINAL_ID:-}" ]; then p="hc:\${HC_TERMINAL_ID}"; fi
[ -n "$p" ] || { cat >/dev/null 2>&1; exit 0; }
f=${q(path.join(dir, 'panes'))}/"$(printf '%s' "$p" | LC_ALL=C tr -c 'A-Za-z0-9._-' '_')"
[ -f "$f" ] || { cat >/dev/null 2>&1; exit 0; }
u="$(head -n 1 "$f")"
r="$(curl -s -m 8 -H 'content-type: application/json' -H "x-lead-pane: $p" --data-binary @- "$u/api/lead/gate?agent=\${1:-claude}" 2>/dev/null)" || exit 0
case "$r" in
deny*) printf '%s\\n' "$r" | sed '1d' >&2; exit 2 ;;
esac
exit 0
`;
}

interface HookEntry {
    matcher?: string;
    hooks?: { type?: string; command?: string; timeout?: number }[];
    [k: string]: unknown;
}

function readJson(file: string): Record<string, unknown> | null {
    try {
        const v = JSON.parse(fs.readFileSync(file, 'utf8'));
        return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
    } catch (err) {
        return (err as NodeJS.ErrnoException)?.code === 'ENOENT' ? {} : null;
    }
}

function writeJson(file: string, value: unknown): void {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    const tmp = `${file}.alma-${process.pid}.tmp`;
    fs.writeFileSync(tmp, `${JSON.stringify(value, null, 2)}\n`);
    fs.renameSync(tmp, file);
}

/**
 * Adds (or repoints) our PreToolUse entry in one agent's config. A config
 * that is not JSON is left alone. Returns whether the file changed.
 */
function ensureHookIn(file: string, command: string): boolean {
    const cfg = readJson(file);
    if (!cfg) return false;
    const hooks = (cfg.hooks && typeof cfg.hooks === 'object' && !Array.isArray(cfg.hooks) ? cfg.hooks : {}) as Record<string, unknown>;
    const list = (Array.isArray(hooks.PreToolUse) ? hooks.PreToolUse : []) as HookEntry[];
    const ours = list.filter(e => e?.hooks?.some(h => typeof h?.command === 'string' && h.command.includes(HOOK_MARK)));
    if (ours.length === 1 && ours[0].hooks?.length === 1 && ours[0].hooks[0].command === command) return false;
    const rest = list.filter(e => !ours.includes(e));
    hooks.PreToolUse = [...rest, { matcher: '*', hooks: [{ type: 'command', command, timeout: 15 }] }];
    cfg.hooks = hooks;
    writeJson(file, cfg);
    return true;
}

export interface HookInstall {
    script: string;
    claude: boolean;
    codex: boolean;
}

/**
 * Writes the hook and registers it with Claude Code and Codex (when they are
 * set up here). Agents read their hooks when a session starts: a session
 * already running gets the gate when it next starts; until then the lead
 * mode note is all it has. Codex runs a new hook once the user trusts it
 * (its /hooks review); Alma does not trust it on their behalf.
 */
export function installLeadHooks(dir: string, home = os.homedir()): HookInstall {
    fs.mkdirSync(path.join(dir, 'panes'), { recursive: true });
    const script = path.join(dir, GATE_SCRIPT_NAME);
    const body = gateScript(dir);
    let same = false;
    try {
        same = fs.readFileSync(script, 'utf8') === body;
    } catch {
        /* first write */
    }
    if (!same) {
        fs.writeFileSync(script, body);
        fs.chmodSync(script, 0o755);
    }
    const cmd = (agent: string) => `sh '${script.replace(/'/g, `'\\''`)}' ${agent}`;
    const has = (d: string) => fs.existsSync(path.join(home, d));
    let claude = false;
    let codex = false;
    try {
        if (has('.claude')) {
            ensureHookIn(path.join(home, '.claude', 'settings.json'), cmd('claude'));
            claude = true;
        }
    } catch (err) {
        console.warn('[lead] claude hook:', err instanceof Error ? err.message : err);
    }
    try {
        if (has('.codex')) {
            ensureHookIn(path.join(home, '.codex', 'hooks.json'), cmd('codex'));
            codex = true;
        }
    } catch (err) {
        console.warn('[lead] codex hook:', err instanceof Error ? err.message : err);
    }
    return { script, claude, codex };
}

/** Puts the panes in `want` (pane → Alma URL) in lead mode and takes every other pane out. */
export function syncPaneMarkers(dir: string, want: Map<string, string>): void {
    const panes = path.join(dir, 'panes');
    fs.mkdirSync(panes, { recursive: true });
    const keep = new Map([...want].map(([pane, url]) => [paneMarkerName(pane), url]));
    for (const name of fs.readdirSync(panes)) {
        if (!keep.has(name)) fs.rmSync(path.join(panes, name), { force: true });
    }
    for (const [name, url] of keep) {
        const file = path.join(panes, name);
        let cur = '';
        try {
            cur = fs.readFileSync(file, 'utf8');
        } catch {
            /* new */
        }
        if (cur !== `${url}\n`) fs.writeFileSync(file, `${url}\n`);
    }
}

/** What a herdr chat is told when its lead mode changes. */
export function leadModeNote(on: boolean): string {
    return on
        ? 'Lead mode is on for this conversation. You lead: plan, split the goal into threads and start them with ' +
              '`alma lead spawn [--agent claude|codex|alma] [--workspace WS] [--cwd DIR] "<title>" "<everything it needs>"`, follow up with ' +
              '`alma lead send`, `alma lead wait` and `alma lead read`, and report to me. Do not edit files or run programs ' +
              'yourself: your shell runs `alma` and text filters only, and other tools that do the work are refused. ' +
              'The alma-lead skill has the details. Reply in one line that you are ready.'
        : 'Lead mode is off for this conversation: you can do the work yourself again. Threads you started keep reporting here. Reply in one line.';
}
