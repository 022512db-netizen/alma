import { atom } from 'jotai';

/**
 * One-shot Appshot capture payload that just arrived from the main process.
 * Set by `useAppshotShortcut()` (mounted once at the app root), consumed once
 * by the active chat page which adds the screenshot as a composer attachment
 * and prepends the AX text outline to the input field, then resets to null
 * so navigating away and back doesn't re-fire.
 *
 * Mirror of Codex's `onAddAppshotContext` payload, shape kept intentionally
 * close so analytics / debugging can cross-reference without translation.
 */
export interface PendingAppshot {
    requestId: string;
    imagePath: string;
    width: number;
    height: number;
    scaleFactor: number;
    axText: string;
    app: {
        bundleIdentifier: string | null;
        name: string;
        pid: number;
        windowId: number | null;
        windowTitle: string | null;
        windowFrame: { x: number; y: number; width: number; height: number } | null;
        iconDataURL: string | null;
    };
    // Renderer-local: monotonic token so consumers can detect a fresh
    // payload even if the requestId happens to repeat.
    token: number;
}

export const pendingAppshotAtom = atom<PendingAppshot | null>(null);

/**
 * Hidden context blocks tied to live appshot attachments. Keyed by the
 * screenshot's file path (same value we set as the attachment's `filePath`)
 * so that adding / removing the image chip stays in lockstep with the
 * AX-text payload. The composer never shows these to the user — they're
 * stitched into the outgoing message at submit time and then cleared.
 *
 * Codex's equivalent is the `onAddAppshotContext` payload that lives
 * silently next to the visible chip in their composer state.
 */
export interface HiddenAppshotContext {
    requestId: string;
    axText: string;
    appName: string;
    bundleId: string | null;
    windowTitle: string | null;
    /** App icon (data URL) used to badge the persistent composer chip so
     *  the user can see at a glance which app the appshot came from. */
    iconDataUrl?: string | null;
}

export const appshotHiddenContextsAtom = atom<Record<string, HiddenAppshotContext>>({});

/**
 * Serialise the hidden contexts for a given set of attachment file paths
 * into a single XML preamble for the outgoing user message. The LLM gets
 * the rich AX text + provenance, the user bubble never shows it (the
 * message renderer strips `<appshot>...</appshot>` runs).
 */
export function serialiseAppshotContexts(contexts: Record<string, HiddenAppshotContext>, attachmentPaths: ReadonlyArray<string | undefined>): string {
    const lines: string[] = [];
    for (const p of attachmentPaths) {
        if (!p) continue;
        const ctx = contexts[p];
        if (!ctx) continue;
        if (!ctx.axText || ctx.axText.trim().length === 0) continue;
        const MAX = 4000;
        const trimmed = ctx.axText.length > MAX ? ctx.axText.slice(0, MAX) + '\n…(truncated)' : ctx.axText;
        const header = `Appshot of ${ctx.appName}${ctx.windowTitle ? ' · ' + ctx.windowTitle : ''}`;
        lines.push(`<appshot app="${ctx.bundleId ?? ''}" name="${ctx.appName}">\n# ${header}\n\n${trimmed}\n</appshot>`);
    }
    return lines.join('\n\n');
}

/**
 * Strip `<appshot>...</appshot>` blocks from a message for visible rendering.
 * Used by the user-message bubble so the AX context stays invisible to the
 * user but remains in the persisted message text the LLM sees. Tolerant of
 * either attribute styles and whitespace around the tags.
 */
export function stripAppshotBlocks(content: string): string {
    return content
        .replace(/\s*<appshot\b[^>]*>[\s\S]*?<\/appshot>\s*/g, '\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
}

/**
 * Light status atom for the overlay UI: starting → fired/failed → idle.
 * Lifecycle is set up by useAppshotShortcut so anywhere in the renderer
 * can subscribe (e.g. the flying animation, status pill in the status bar).
 */
export type AppshotPhase = 'idle' | 'starting' | 'success' | 'failed';
export const appshotPhaseAtom = atom<{ phase: AppshotPhase; requestId: string | null; reason?: string }>({
    phase: 'idle',
    requestId: null,
});

let nextToken = 1;
export function nextAppshotToken(): number {
    return nextToken++;
}
