/**
 * Preview PIP — the in-app browser's entry into the shared PIP stack.
 *
 * This used to own its own BrowserWindow. It is now a thin adapter over
 * `pip/pipStack.ts`, so the browser mirror and the Computer-Use mirror live in
 * ONE floating panel (as they do in Codex, whose native PIPStack holds a
 * presentation per browser tab and per CUA session). Existing call sites
 * (iabManager auto-show, the `/api/iab/pip/*` routes, the tray/menu items) keep
 * working unchanged.
 */

import { upsertPresentation, invalidatePresentation, isPipStackOpen, listPipItems, hidePipStack } from './pip/pipStack';

const browserItemId = (workspace: string | undefined): string => `browser:${workspace ?? 'sole'}`;

/**
 * Open (or refocus) the PIP mirroring the given workspace's in-app browser.
 * `thread` is the thread the agent browses for: its title tells mirrors apart,
 * and expanding the PIP opens that thread.
 */
export function showPreviewPip(workspace?: string, thread?: { id: string; title?: string }, opts: { auto?: boolean } = {}): void {
    // G164: the Go server keeps the PIP stack (server-go/internal/pip).
    if (process.env.ALMA_GO_PIP === '1') return;
    upsertPresentation({
        auto: opts.auto,
        id: browserItemId(workspace),
        kind: 'browser',
        label: thread?.title?.trim() || 'Browser',
        threadId: thread?.id,
        workspace,
    });
}

export function hidePreviewPip(): void {
    const browserItems = listPipItems().filter(i => i.kind === 'browser');
    if (browserItems.length === 0) {
        hidePipStack();
        return;
    }
    // Retire only the browser presentations; a live Computer-Use mirror in the
    // same panel must survive "close the browser preview".
    for (const item of browserItems) invalidatePresentation(item.id);
}

/** Retire just one workspace's browser mirror (its panel came on screen). */
export function hidePreviewPipFor(workspace: string): void {
    const item = listPipItems().find(i => i.kind === 'browser' && i.id === browserItemId(workspace));
    if (!item) return;
    if (listPipItems().length === 1) {
        hidePipStack();
        return;
    }
    invalidatePresentation(item.id);
}

export function isPreviewPipOpen(): boolean {
    return isPipStackOpen() && listPipItems().some(i => i.kind === 'browser');
}

export function getPreviewPipWorkspace(): string | undefined {
    return listPipItems().find(i => i.kind === 'browser')?.workspace;
}
