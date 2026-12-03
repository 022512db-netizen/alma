/**
 * Lead mode's Bash limit (docs/lead.md): a lead chat's Bash runs `alma …`
 * and text filters only. The service registers which chats lead; the Bash
 * tool asks here, so it does not load the service.
 */
import { leadBashDenial, leadBashRefusal } from './core';

let isLead: ((threadId: string) => boolean) | null = null;

export function setLeadThreadCheck(fn: ((threadId: string) => boolean) | null): void {
    isLead = fn;
}

export function isLeadThread(threadId: string | null | undefined): boolean {
    if (!threadId || !isLead) return false;
    try {
        return isLead(threadId);
    } catch {
        return false;
    }
}

/** The denial for a lead chat's command, or null when it may run. */
export function leadBashGate(threadId: string | null | undefined, command: string): string | null {
    if (!isLeadThread(threadId)) return null;
    const why = leadBashRefusal(command);
    return why ? leadBashDenial(why) : null;
}

/** The tools a lead's turn asks for. */
export const LEAD_TOOL_KEYS = ['Bash', 'BashOutput', 'Skill', 'WebSearch', 'WebFetch', 'AskUserQuestion'] as const;

/** All a lead's turn may hold: its tools, stopping its own shells, and the in-chat charts and widgets it reports with. */
const LEAD_ALLOWED = new Set<string>([...LEAD_TOOL_KEYS, 'KillShell', 'widgetReadme', 'widgetRenderer', 'pieChart', 'barChart']);

/**
 * A lead chat's turn tools, after every other gate: nothing that reads or
 * writes files or runs code (run_script, Task, a skill's or artifact mode's
 * Read/Write/Edit, what ToolSearch could load). Unchanged for other chats.
 */
export function leadToolGate<T>(
    threadId: string | null | undefined,
    tools: Record<string, T> | undefined,
    keys: { effectiveToolKeys: string[]; initialActiveTools?: string[] }
): { tools: Record<string, T> | undefined; effectiveToolKeys: string[]; initialActiveTools?: string[] } {
    if (!tools || !isLeadThread(threadId)) return { tools, ...keys };
    const kept = Object.fromEntries(Object.entries(tools).filter(([name]) => LEAD_ALLOWED.has(name)));
    return {
        tools: kept,
        effectiveToolKeys: keys.effectiveToolKeys.filter(n => n in kept),
        ...(keys.initialActiveTools ? { initialActiveTools: keys.initialActiveTools.filter(n => n in kept) } : {}),
    };
}
