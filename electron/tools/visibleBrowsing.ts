/**
 * "Visible agent browsing" gate.
 *
 * When the `visibleAgentBrowsing` setting is on and the user has the artifact
 * sidebar's in-app browser open for the running thread's workspace, the built-in
 * web tools (WebFetch / WebSearch) run inside that visible tab instead of a
 * hidden off-screen window — so the user watches the agent navigate in real
 * time (the Codex "watch it browse" moment). Otherwise the tools fall back to
 * their hidden-window path, so nothing regresses when no browser is open.
 *
 * We deliberately only route to the *current thread's* workspace browser: a
 * background thread must never hijack the sidebar the user is actively viewing.
 */

import type { WebContents } from 'electron';
import { databaseService } from '../database-sqlite';
import { toolHooksContext } from './toolHooks';
import { iabManager } from './iabManager';

/** Read the `visibleAgentBrowsing` flag from the single settings JSON blob. */
export function isVisibleAgentBrowsingEnabled(): boolean {
    try {
        const settings = databaseService.getSettings();
        if (!settings?.settingsData) return false;
        return JSON.parse(settings.settingsData)?.visibleAgentBrowsing === true;
    } catch {
        return false;
    }
}

/** The workspace id of the thread currently executing this tool, if any. */
function currentWorkspaceId(): string | undefined {
    try {
        const threadId = toolHooksContext.getContext()?.threadId;
        if (!threadId) return undefined;
        return databaseService.getThreadById(threadId)?.workspaceId ?? undefined;
    } catch {
        return undefined;
    }
}

/**
 * The guest WebContents to drive for visible browsing, or null to use the
 * hidden-window path. Non-null only when the setting is on AND the current
 * thread's workspace has a live in-app browser bound.
 */
export function resolveVisibleBrowsingWc(): { wc: WebContents; workspaceId: string } | null {
    if (!isVisibleAgentBrowsingEnabled()) return null;
    const workspaceId = currentWorkspaceId();
    if (!workspaceId || !iabManager.hasLiveTarget(workspaceId)) return null;
    const wc = iabManager.toolWebContents(workspaceId);
    return wc ? { wc, workspaceId } : null;
}
