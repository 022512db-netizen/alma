// Detects and opens the localhost/loopback preview URLs the assistant writes in its
// message text (e.g. `http://localhost:3000`). When such a URL appears — as inline
// code or a bare autolink — it renders as a refined one-click chip that opens the
// Artifact Sidebar's Preview tab and boots the workspace preview server.
//
// Mirrors the live-store pattern in fileReference.ts: a completed (memoized) message
// block does NOT re-render on ArtifactWorkspaceContext changes, and the callbacks it
// captured at render time can be stale (bound to a null workspace). So the open action
// is read from a module-level snapshot the provider keeps current, and invoked at
// CLICK time — sidestepping the stale closure entirely.

// http(s)://<loopback host>[:port][/path]. Anchored to both ends so a half-streamed
// URL ("http://localhost:30") stays inert until the whole thing has arrived.
const LOCALHOST_URL_RE = /^https?:\/\/(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])(?::\d{1,5})?(?:\/\S*)?$/i;

export interface ParsedPreviewUrl {
    /** The full URL, trimmed. */
    url: string;
    /** Compact host[:port][/path] shown on the chip — scheme + trailing slash stripped. */
    label: string;
}

// Cheap syntactic gate: does this text LOOK like a localhost preview URL? Used at
// render time so the chip appears the moment the URL finishes streaming; the open
// action no-ops safely if there is no workspace/preview to open.
export function looksLikePreviewUrl(raw: string): boolean {
    const s = raw.trim();
    if (!s || s.length > 256) return false;
    return LOCALHOST_URL_RE.test(s);
}

export function parsePreviewUrl(raw: string): ParsedPreviewUrl | null {
    const s = raw.trim();
    if (!looksLikePreviewUrl(s)) return null;
    // Strip the scheme and any trailing slash for a clean, compact label.
    const label = s.replace(/^https?:\/\//i, '').replace(/\/+$/, '');
    return { url: s, label };
}

// Live snapshot of the "open the Preview panel" action, published by
// ArtifactWorkspaceContext. Read at click time rather than closed over, so a
// completed message's chip opens against the current workspace even though its
// render captured a stale/absent context.
type OpenPreview = (url?: string) => void;
let liveOpenPreview: OpenPreview | null = null;

export function publishPreviewOpener(openPreview: OpenPreview | null): void {
    liveOpenPreview = openPreview;
}

export function openPreviewLive(url?: string): void {
    liveOpenPreview?.(url);
}
