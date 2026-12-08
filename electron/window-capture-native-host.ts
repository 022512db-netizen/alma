/**
 * Window capture bridge for the native desktop app (desktop-native).
 *
 * In Electron, POST /api/window-capture (`alma capture`) asks the main
 * window's renderer to run the capture pipeline. The native app runs this
 * server headless as a sidecar, with no BrowserWindow, so it registers a
 * loopback endpoint here and the route forwards to it while it answers:
 *
 *   POST /api/window-capture/native-host {url, token, session?}   (loopback callers only)
 *   POST <url>/capture {redact?, background?, padding?, shadow?}
 *        -> 200 image/png (the composed capture) | {error}
 *
 * with the header X-Alma-Capture-Token: <token>. When the host is gone (the
 * app quit, a stale registration) the route falls back to the renderer
 * bridge, which answers "Alma main window is not available" headless.
 */

import { sessionEnvFrom } from './screen-linux-session';
import { parsePrivacyReply, type PrivacyReply } from './screen-privacy';
import type { HeadlessCaptureOptions } from './services/windowCaptureService';

interface CaptureNativeHost {
    url: string;
    token: string;
    /** On Linux, the app's DISPLAY, WAYLAND_DISPLAY, XAUTHORITY… (screen-linux-session.ts). */
    session: Record<string, string> | null;
}

let host: CaptureNativeHost | null = null;

// The renderer bridge's own timeout (HEADLESS_CAPTURE_TIMEOUT_MS) plus slack.
const TIMEOUT_MS = 25_000;

/**
 * Registers the native app's endpoint; returns an error message or null.
 * `session` is the graphical session the app runs in (Linux), which the
 * remote screen uses when this server was started outside it.
 */
export function registerCaptureNativeHost(url: unknown, token: unknown, session?: unknown): string | null {
    if (typeof url !== 'string' || typeof token !== 'string' || token.length < 16) {
        return 'url and token (16+ characters) are required';
    }
    let parsed: URL;
    try {
        parsed = new URL(url);
    } catch {
        return 'invalid url';
    }
    if (parsed.protocol !== 'http:' || !['127.0.0.1', '[::1]', 'localhost'].includes(parsed.hostname)) {
        return 'the capture host must be an http loopback URL';
    }
    const next = { url: url.replace(/\/+$/, ''), token, session: sessionEnvFrom(session) };
    const changed = !host || host.url !== next.url || host.token !== next.token;
    host = next;
    // A new host (the app or this server started again) gets this server's blockers,
    // maybe none: what an earlier server started is not held any longer.
    if (changed) postKeepAwake();
    return null;
}

/** Forgets the host if it is still this one (the Go server's capture found it gone). */
export function dropCaptureNativeHost(url: string, token: string): void {
    if (host && host.url === url && host.token === token) host = null;
}

// powerSaveBlocker's started blockers (id -> prevent-display-sleep), held by
// the native app while any is started; sent whole on every change and to a
// newly registered host.
let keepAwake: Record<string, boolean> = {};

export function setNativeKeepAwake(blockers: Record<string, boolean>): void {
    keepAwake = { ...blockers };
    postKeepAwake();
}

function postKeepAwake(): void {
    const h = host;
    if (!h) return;
    fetch(`${h.url}/keep-awake`, {
        method: 'POST',
        headers: { 'X-Alma-Capture-Token': h.token, 'Content-Type': 'application/json' },
        body: JSON.stringify({ blockers: keepAwake }),
        signal: AbortSignal.timeout(5_000),
    }).catch(() => {});
}

/**
 * Asks the native app for the composed PNG. Null when there is no host or
 * it did not answer (it is then dropped), so the caller falls back to the
 * renderer bridge; an Error carries the app's own message.
 */
export async function captureViaNativeHost(options: HeadlessCaptureOptions): Promise<Buffer | Error | null> {
    const h = host;
    if (!h) return null;
    let res: Response;
    try {
        res = await fetch(`${h.url}/capture`, {
            method: 'POST',
            headers: { 'X-Alma-Capture-Token': h.token, 'Content-Type': 'application/json' },
            body: JSON.stringify(options),
            signal: AbortSignal.timeout(TIMEOUT_MS),
        });
    } catch (error) {
        if ((error as Error | undefined)?.name === 'TimeoutError') {
            return new Error('Timed out waiting for the window capture to complete');
        }
        if (host === h) host = null;
        return null;
    }
    if (!res.ok) {
        const body = (await res.json().catch(() => null)) as { error?: string } | null;
        return new Error(body?.error || `Window capture failed (${res.status})`);
    }
    return Buffer.from(await res.arrayBuffer());
}

/** One desktopCapturer source as the native app lists it (no thumbnails). */
export interface NativeCaptureSource {
    id: string;
    name: string;
    display_id: string;
}

/**
 * The screens and windows the native app can capture (GET <url>/sources?types=screen,window),
 * shaped like desktopCapturer's sources; [] without a host or an answer.
 */
export async function listNativeCaptureSources(types: string[]): Promise<NativeCaptureSource[]> {
    const h = host;
    if (!h) return [];
    try {
        const res = await fetch(`${h.url}/sources?types=${encodeURIComponent(types.join(','))}`, {
            headers: { 'X-Alma-Capture-Token': h.token },
            signal: AbortSignal.timeout(5_000),
        });
        if (!res.ok) return [];
        const body = (await res.json().catch(() => null)) as { sources?: unknown } | null;
        if (!body || !Array.isArray(body.sources)) return [];
        return body.sources
            .filter((s): s is Record<string, unknown> => !!s && typeof s === 'object' && typeof (s as { id?: unknown }).id === 'string')
            .map(s => ({
                id: String(s.id),
                name: typeof s.name === 'string' ? s.name : '',
                display_id: typeof s.display_id === 'string' ? s.display_id : '',
            }));
    } catch {
        return [];
    }
}

/** The native app has the phone's view of the screen (Windows: sl_winscreen.go). */
/** The graphical session the native app reported it runs in, if it did. */
export function nativeHostSession(): Record<string, string> | null {
    return host?.session ?? null;
}

export function hasNativeHost(): boolean {
    return host !== null;
}

/**
 * Whether the native app's host is registered within ms. The Go server
 * starts this server on demand (the phone's /ws/screen among the first
 * requests) and hands it the host only once it is up.
 */
export async function waitForNativeHost(ms: number): Promise<boolean> {
    const until = Date.now() + ms;
    while (!host && Date.now() < until) await new Promise(r => setTimeout(r, 100));
    return host !== null;
}

/** An error from the native app's screen routes; code 'locked' for the lock screen. */
export class NativeScreenError extends Error {
    constructor(
        message: string,
        readonly code?: string
    ) {
        super(message);
    }
}

async function nativeScreenPost(path: string, body: unknown, timeoutMs: number): Promise<Response> {
    const h = host;
    if (!h) throw new NativeScreenError('Open the Alma app on this computer to stream and control its screen');
    let res: Response;
    try {
        res = await fetch(`${h.url}${path}`, {
            method: 'POST',
            headers: { 'X-Alma-Capture-Token': h.token, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
            signal: AbortSignal.timeout(timeoutMs),
        });
    } catch (error) {
        if ((error as Error | undefined)?.name === 'TimeoutError') throw new NativeScreenError('The Alma app did not answer in time');
        throw new NativeScreenError('Open the Alma app on this computer to stream and control its screen');
    }
    if (res.status === 404) throw new NativeScreenError('Update the Alma app on this computer to stream and control its screen');
    if (!res.ok) {
        const b = (await res.json().catch(() => null)) as { error?: string; code?: string } | null;
        throw new NativeScreenError(b?.error || `The Alma app failed (${res.status})`, b?.code);
    }
    return res;
}

/** A JPEG of one display (POST <url>/screen/shot). */
export async function nativeScreenShot(args: {
    displayId?: number;
    maxWidth: number;
    quality: number;
    cursor: boolean;
}): Promise<{ data: string; width: number; height: number }> {
    const res = await nativeScreenPost('/screen/shot', args, 10_000);
    const buf = Buffer.from(await res.arrayBuffer());
    return { data: buf.toString('base64'), width: Number(res.headers.get('x-width')) || 0, height: Number(res.headers.get('x-height')) || 0 };
}

/** The phone's pointer, wheel and keys on the computer (POST <url>/screen/input). */
export async function nativeScreenInput(args: unknown): Promise<void> {
    await nativeScreenPost('/screen/input', args, 5_000);
}

/**
 * The lock screen (POST <url>/screen/state): locked, and whether the Alma
 * Screen service is there to show and unlock it. An app without the route
 * is never "locked" here: it keeps the at-the-computer path.
 */
export async function nativeScreenState(): Promise<{ locked: boolean; service: boolean }> {
    const res = await nativeScreenPost('/screen/state', {}, 5_000);
    const b = (await res.json().catch(() => null)) as { locked?: unknown; service?: unknown } | null;
    return { locked: b?.locked === true, service: b?.service === true };
}

/** Types password into Windows' sign-in screen (POST <url>/screen/unlock). */
export async function nativeScreenUnlock(password: string): Promise<'unlocked' | 'not_locked' | 'still_locked'> {
    // Lifting the curtain, typing, and waiting for the session to unlock.
    const res = await nativeScreenPost('/screen/unlock', { password }, 25_000);
    const b = (await res.json().catch(() => null)) as { outcome?: unknown } | null;
    const outcome = b?.outcome;
    if (outcome === 'unlocked' || outcome === 'not_locked' || outcome === 'still_locked') return outcome;
    throw new NativeScreenError('The Alma app gave no answer to the unlock');
}

/**
 * The privacy screen over the computer's monitors (POST <url>/screen/privacy,
 * sl_privacy.go): up for ttlMs past this ask, or down.
 */
export async function nativeScreenPrivacy(on: boolean, ttlMs: number): Promise<PrivacyReply> {
    const res = await nativeScreenPost('/screen/privacy', { on, ttlMs }, 8_000);
    return parsePrivacyReply(await res.json().catch(() => null));
}

/** Locks the session (POST <url>/screen/lock). */
export async function nativeScreenLock(): Promise<void> {
    await nativeScreenPost('/screen/lock', {}, 5_000);
}

/** A window on the computer, as the phone's window picker lists it (sl_winwindow.go). */
export interface NativeScreenWindow {
    id: number;
    pid: number;
    app: string;
    title: string;
    x: number;
    y: number;
    width: number;
    height: number;
    displayId: number;
    focused?: boolean;
    icon?: string;
    thumb?: string;
    thumbWidth?: number;
    thumbHeight?: number;
}

/** Where a captured window is now. */
export interface NativeScreenWindowInfo {
    app: string;
    title: string;
    width: number;
    height: number;
    displayId: number;
}

/** The windows the phone can pick from, front to back (POST <url>/screen/windows). */
export async function nativeScreenWindows(args: { icons: boolean; thumbWidth: number }): Promise<NativeScreenWindow[]> {
    // Thumbnails draw every window: give a full desktop the time it takes.
    const res = await nativeScreenPost('/screen/windows', args, 15_000);
    const b = (await res.json().catch(() => null)) as { windows?: NativeScreenWindow[] } | null;
    return Array.isArray(b?.windows) ? b.windows : [];
}

/**
 * One window alone as a JPEG, and where it is now (POST <url>/screen/shot with
 * a windowId). A window that is gone throws code 'window_closed'; so does an
 * app too old to know windows, so the phone falls back to the display.
 */
export async function nativeScreenShotWindow(args: {
    windowId: number;
    maxWidth: number;
    quality: number;
    cursor: boolean;
}): Promise<{ data: string; width: number; height: number; window: NativeScreenWindowInfo }> {
    const res = await nativeScreenPost('/screen/shot', args, 10_000);
    const header = res.headers.get('x-window');
    let window: NativeScreenWindowInfo | null = null;
    try {
        window = header ? (JSON.parse(decodeURIComponent(header)) as NativeScreenWindowInfo) : null;
    } catch {
        window = null;
    }
    if (!window) throw new NativeScreenError('Update the Alma app on this computer to show a single window (window_closed)', 'window_closed');
    const buf = Buffer.from(await res.arrayBuffer());
    return { data: buf.toString('base64'), width: Number(res.headers.get('x-width')) || 0, height: Number(res.headers.get('x-height')) || 0, window };
}

/** Restores the window when minimised and brings it to the front (POST <url>/screen/focus). */
export async function nativeScreenFocusWindow(windowId: number): Promise<void> {
    await nativeScreenPost('/screen/focus', { windowId }, 5_000);
}

/** Asks the window to close, as its x would (POST <url>/screen/close). */
export async function nativeScreenCloseWindow(windowId: number): Promise<void> {
    await nativeScreenPost('/screen/close', { windowId }, 5_000);
}
