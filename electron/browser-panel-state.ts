/**
 * Shared flag: is the artifact sidebar's Browser panel currently visible to the
 * user? The renderer reports this (iab:browser-visible → main.ts); iabManager
 * reads it to decide whether to auto-show the floating PIP mirror (only when the
 * user CAN'T already see the page). Kept in its own module to avoid a circular
 * import between main.ts and iabManager.
 */

// The workspace whose Browser panel is on screen (one sidebar, so at most one).
let visibleWorkspace: string | null = null;

export function setBrowserPanelVisible(workspaceId: string, v: boolean): void {
    if (v) visibleWorkspace = workspaceId;
    else if (visibleWorkspace === workspaceId) visibleWorkspace = null;
}

/** Is the Browser panel on screen — for `workspaceId` when given, else for any workspace? */
export function isBrowserPanelVisible(workspaceId?: string): boolean {
    return workspaceId ? visibleWorkspace === workspaceId : visibleWorkspace !== null;
}
