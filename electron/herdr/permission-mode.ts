/**
 * Per-pane permission tier for interactive coding agents that prompt for
 * approval (Claude Code and Codex). Mirrors server-go/internal/herdr/permission_mode.go.
 */

export type HerdrPermissionMode = 'ask' | 'bypass';

/** Whether agent supports an interactive ask/bypass permission tier. */
export function supportsPermissionMode(agent: string | null | undefined): agent is 'claude' | 'codex' {
    return agent === 'claude' || agent === 'codex';
}

/** Normalizes a requested permission mode to 'ask' | 'bypass', or undefined for invalid input. */
export function parsePermissionMode(raw: unknown): HerdrPermissionMode | undefined {
    if (typeof raw !== 'string') return undefined;
    const v = raw.trim().toLowerCase();
    if (v === 'ask' || v === 'bypass') return v;
    return undefined;
}

function isClaudeBypassMode(v: string): boolean {
    const low = v.toLowerCase();
    return low === 'bypasspermissions' || low === 'dontask';
}

/** Infers 'ask' or 'bypass' from an agent's CLI flag list (without argv[0]). */
export function permissionModeFromArgs(agent: string | null | undefined, args: readonly string[] | undefined): HerdrPermissionMode | undefined {
    if (!supportsPermissionMode(agent)) return undefined;
    const list = args ?? [];
    if (agent === 'claude') {
        for (let i = 0; i < list.length; i++) {
            const a = list[i];
            if (a === '--') break;
            if (a === '--dangerously-skip-permissions') return 'bypass';
            if (a === '--permission-mode' && i + 1 < list.length) {
                if (isClaudeBypassMode(list[i + 1])) return 'bypass';
                i++;
                continue;
            }
            if (a.startsWith('--permission-mode=')) {
                if (isClaudeBypassMode(a.slice('--permission-mode='.length))) return 'bypass';
            }
        }
        return 'ask';
    }
    if (agent === 'codex') {
        for (let i = 0; i < list.length; i++) {
            const a = list[i];
            if (a === '--') break;
            if (a === '--dangerously-bypass-approvals-and-sandbox' || a === '--yolo') return 'bypass';
            if ((a === '-a' || a === '--ask-for-approval') && i + 1 < list.length) {
                if (list[i + 1].toLowerCase() === 'never') return 'bypass';
                i++;
                continue;
            }
            if (a.startsWith('-a=') && a.slice('-a='.length).toLowerCase() === 'never') return 'bypass';
            if (a.startsWith('--ask-for-approval=') && a.slice('--ask-for-approval='.length).toLowerCase() === 'never') return 'bypass';
        }
        return 'ask';
    }
    return undefined;
}

/** Infers 'ask' or 'bypass' from a process's full argv (skipping argv[0] binary name). */
export function permissionModeFromArgv(agent: string | null | undefined, argv: readonly string[] | undefined): HerdrPermissionMode | undefined {
    if (!supportsPermissionMode(agent)) return undefined;
    const list = argv ?? [];
    if (list.length > 0 && !list[0].startsWith('-')) {
        return permissionModeFromArgs(agent, list.slice(1));
    }
    return permissionModeFromArgs(agent, list);
}

/** Rewrites agent CLI flags to enforce mode ('ask' or 'bypass') while keeping unrelated flags. */
export function applyPermissionMode(agent: string, flags: readonly string[], mode: HerdrPermissionMode): string[] {
    if (!supportsPermissionMode(agent)) return [...flags];
    const out: string[] = [];
    if (agent === 'claude') {
        for (let i = 0; i < flags.length; i++) {
            const a = flags[i];
            if (a === '--') {
                out.push(...flags.slice(i));
                break;
            }
            if (a === '--dangerously-skip-permissions') continue;
            if (a === '--permission-mode' && i + 1 < flags.length) {
                const v = flags[i + 1];
                if (mode === 'bypass' || isClaudeBypassMode(v)) {
                    i++;
                    continue;
                }
                out.push(a, v);
                i++;
                continue;
            }
            if (a.startsWith('--permission-mode=')) {
                const v = a.slice('--permission-mode='.length);
                if (mode === 'bypass' || isClaudeBypassMode(v)) continue;
            }
            out.push(a);
        }
        if (mode === 'bypass') out.unshift('--dangerously-skip-permissions');
        return out;
    }
    if (agent === 'codex') {
        for (let i = 0; i < flags.length; i++) {
            const a = flags[i];
            if (a === '--') {
                out.push(...flags.slice(i));
                break;
            }
            if (a === '--dangerously-bypass-approvals-and-sandbox' || a === '--yolo') continue;
            if (mode === 'bypass') {
                if (a === '--full-auto') continue;
                if ((a === '-a' || a === '--ask-for-approval' || a === '-s' || a === '--sandbox') && i + 1 < flags.length) {
                    i++;
                    continue;
                }
                if (a.startsWith('-a=') || a.startsWith('--ask-for-approval=') || a.startsWith('-s=') || a.startsWith('--sandbox=')) continue;
            } else {
                if ((a === '-a' || a === '--ask-for-approval') && i + 1 < flags.length) {
                    if (flags[i + 1].toLowerCase() === 'never') {
                        i++;
                        continue;
                    }
                    out.push(a, flags[i + 1]);
                    i++;
                    continue;
                }
                if (a.startsWith('-a=') && a.slice('-a='.length).toLowerCase() === 'never') continue;
                if (a.startsWith('--ask-for-approval=') && a.slice('--ask-for-approval='.length).toLowerCase() === 'never') continue;
            }
            out.push(a);
        }
        if (mode === 'bypass') out.unshift('--dangerously-bypass-approvals-and-sandbox');
        return out;
    }
    return [...flags];
}
