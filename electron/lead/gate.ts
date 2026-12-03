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
