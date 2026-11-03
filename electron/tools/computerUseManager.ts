import { app, systemPreferences } from 'electron';
import { spawn, type ChildProcess } from 'node:child_process';
import { createConnection, type Socket } from 'node:net';
import { existsSync, mkdirSync } from 'node:fs';
import { randomBytes, createHash } from 'node:crypto';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import os from 'node:os';

// -----------------------------------------------------------------------------
// Types — mirrors computer-use/src/Protocol.swift
// -----------------------------------------------------------------------------

export interface CUErrorPayload {
    code: string;
    message: string;
    hint?: string;
}

interface WireResponse {
    id: string;
    ok: boolean;
    data?: unknown;
    error?: CUErrorPayload;
}

/**
 * Server-push event line from the daemon — currently only used by the
 * Appshot bare-modifier monitor. Distinguished from regular responses by
 * the `evt: true` field (no `id` correlation).
 */
interface WireEvent {
    evt: true;
    topic: string;
    payload: unknown;
}

export type AppshotHotkey = 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift';

export interface AppshotMonitorEvent {
    type: 'ready' | 'down' | 'error';
    hotkey?: AppshotHotkey;
    /** Present on 'down' events: the user's frontmost window captured at
     *  the instant the hotkey fired (Swift side, on the monitor thread).
     *  Lets the main process skip a second daemon RPC AND avoids the
     *  race where focus changes between key press and frontmost query. */
    frontmost?: AppshotFrontmostWindow;
    message?: string;
}

/** Late update emitted by the daemon after appshot_capture has already
 *  returned. The screenshot path lands quickly (CGWindowList ~5-20ms);
 *  the AX text outline can take 100-1000ms for big trees (Mail, Outlook),
 *  so we publish it out-of-band so the visual half doesn't wait. The
 *  hidden context map in the renderer is keyed by `imagePath` and gets
 *  the AX text dropped in whenever it resolves — by submit time it's
 *  almost always present. */
export interface AppshotUpdateEvent {
    type: 'axText';
    imagePath: string;
    axText: string;
}

export interface AppshotFrontmostWindow {
    found: boolean;
    bundleIdentifier?: string | null;
    name?: string;
    pid?: number;
    windowId?: number | null;
    windowTitle?: string | null;
    windowFrame?: { x: number; y: number; width: number; height: number } | null;
    iconDataURL?: string | null;
    scaleFactor?: number;
}

export interface AppshotCaptureResult {
    imagePath: string;
    width: number;
    height: number;
    scaleFactor: number;
    axText: string;
    app: AppshotFrontmostWindow & { found: true };
}

export class ComputerUseError extends Error {
    code: string;
    hint?: string;
    constructor(payload: CUErrorPayload) {
        super(payload.message);
        this.name = 'ComputerUseError';
        this.code = payload.code;
        this.hint = payload.hint;
    }
}

interface Pending {
    resolve: (v: unknown) => void;
    reject: (e: Error) => void;
    timer: NodeJS.Timeout;
}

// -----------------------------------------------------------------------------
// Path resolution
//
// Dev: ./computer-use/Alma Computer Use.app — built by `pnpm build:computer-use`.
// Packaged: Resources/Alma Computer Use.app — bundled by electron-builder.
// -----------------------------------------------------------------------------

function resolveHelperBinary(): string | null {
    const candidates: string[] = [];

    // Packaged app (electron-builder copies to Contents/Resources/...)
    if (process.resourcesPath) {
        candidates.push(path.join(process.resourcesPath, 'Alma Computer Use.app', 'Contents', 'MacOS', 'AlmaComputerUse'));
    }

    // Dev — starting from this file's location, walk up to the repo root.
    try {
        const selfDir = path.dirname(fileURLToPath(import.meta.url));
        const devCandidates = [path.join(selfDir, '..', '..', 'computer-use'), path.join(selfDir, '..', '..', '..', 'computer-use')];
        for (const base of devCandidates) {
            candidates.push(path.join(base, 'Alma Computer Use.app', 'Contents', 'MacOS', 'AlmaComputerUse'));
        }
    } catch {
        // fileURLToPath can throw in some bundling scenarios; ignore.
    }

    // Dev fallback via Electron's app root (mirrors skillsManager).
    try {
        const appRoot = app.getAppPath();
        candidates.push(
            path.join(appRoot, 'computer-use', 'Alma Computer Use.app', 'Contents', 'MacOS', 'AlmaComputerUse'),
            path.join(appRoot, '..', 'computer-use', 'Alma Computer Use.app', 'Contents', 'MacOS', 'AlmaComputerUse')
        );
    } catch {
        /* app not ready yet during module import */
    }

    for (const p of candidates) {
        if (existsSync(p)) return p;
    }
    return null;
}

function defaultSocketPath(): string {
    // userData == ~/Library/Application Support/Alma on macOS.
    const base = app.isReady() ? app.getPath('userData') : path.join(os.homedir(), 'Library', 'Application Support', 'Alma');
    mkdirSync(base, { recursive: true });

    // One socket per helper BINARY, not one socket per machine.
    //
    // Every build of Alma used to meet at `computer-use.sock`, so whichever
    // daemon got there first answered for all of them. On a developer's machine
    // that means the installed app can end up talking to a dev-built helper —
    // which is ad-hoc signed while the shipped one carries a Developer ID, even
    // though both declare the identifier com.yetone.alma.computer-use. TCC keys
    // a grant to the signature, so the installed app's permission checks were
    // answered by a helper that can never hold one: no dialog, nothing in
    // System Settings, two permanent red crosses. Namespacing by binary path
    // makes the two physically unable to meet.
    const helper = resolveHelperBinary();
    if (!helper) return path.join(base, 'computer-use.sock');
    const tag = createHash('sha1').update(helper).digest('hex').slice(0, 8);
    return path.join(base, `computer-use-${tag}.sock`);
}

// -----------------------------------------------------------------------------
// Manager
// -----------------------------------------------------------------------------

/**
 * How long the helper daemon stays alive with no requests.
 *
 * Both spawn sites must pass the same value — the manager in the main process
 * and the MCP server in its own process — because whichever starts the daemon
 * first decides its lifetime for everyone. They previously passed 900 and 1800
 * while the binary defaulted to 600, so the effective idle timeout depended on
 * which one happened to win the race.
 */
export const CU_DAEMON_IDLE_SECONDS = 900;

const CONNECT_TIMEOUT_MS = 4_000;
const REQUEST_TIMEOUT_MS = 20_000;
const SHOT_TIMEOUT_MS = 30_000;

export type RemoteInputArgs =
    | {
          kind: 'pointer';
          action: 'move' | 'down' | 'up' | 'click' | 'double' | 'right' | 'middle';
          x: number;
          y: number;
          button?: 'left' | 'right' | 'middle';
          display_id?: number;
          window_id?: number;
      }
    | { kind: 'scroll'; x: number; y: number; dx: number; dy: number; display_id?: number; window_id?: number }
    | { kind: 'key'; key: string; display_id?: number }
    | { kind: 'text'; text: string; display_id?: number };

export interface ScreenWindowRow {
    id: number;
    pid: number;
    app: string;
    bundleId?: string;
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

export interface ShotWindowResult {
    path: string;
    width: number;
    height: number;
    window: { x: number; y: number; width: number; height: number; app: string; title: string; bundleId?: string; displayId: number };
}

type Cmd =
    | 'ping'
    | 'permissions'
    | 'grant'
    | 'apps'
    | 'list_apps'
    | 'launch_app'
    | 'windows'
    | 'snap'
    | 'get_app_state'
    | 'click'
    | 'perform_secondary_action'
    | 'drag'
    | 'type'
    | 'type_text'
    | 'press'
    | 'press_key'
    | 'set_value'
    | 'select_text'
    | 'scroll'
    | 'raise'
    | 'shot'
    | 'shot_display'
    | 'remote_input'
    | 'session_state'
    | 'screen_windows'
    | 'shot_window'
    | 'focus_window'
    | 'lock_screen'
    | 'unlock_screen'
    | 'lens'
    | 'appshot_monitor_start'
    | 'appshot_monitor_stop'
    | 'appshot_frontmost'
    | 'appshot_capture'
    | 'shutdown';

export type MouseButton = 'left' | 'right' | 'middle';
export type ClickStrategy = 'auto' | 'physical' | 'ax';

export interface ClickRefArgs {
    ref: string;
    strategy?: ClickStrategy;
    button?: MouseButton;
    click_count?: number;
    show_cursor?: boolean;
}

export interface ClickPixelArgs {
    x: number;
    y: number;
    pid?: number;
    button?: MouseButton;
    click_count?: number;
    show_cursor?: boolean;
}

export interface GetAppStateArgs {
    bundle?: string;
    pid?: number;
    window_id?: number;
    depth?: number;
    interactive_only?: boolean;
    include_screenshot?: boolean;
    screenshot_max_width?: number;
    screenshot_path?: string;
}

export interface DragArgs {
    start_x: number;
    start_y: number;
    end_x: number;
    end_y: number;
    pid?: number;
    button?: MouseButton;
    show_cursor?: boolean;
}

export interface TypeTextArgs {
    text: string;
    pid?: number;
    bundle?: string;
    ref?: string;
    input_method?: 'auto' | 'physical' | 'unicode' | 'ax';
    show_cursor?: boolean;
}

class ComputerUseManager {
    private child: ChildProcess | null = null;
    private sock: Socket | null = null;
    private connecting: Promise<void> | null = null;
    private pending = new Map<string, Pending>();
    private readBuffer = Buffer.alloc(0);
    private socketPath = defaultSocketPath();
    private appshotMonitorListeners = new Set<(e: AppshotMonitorEvent) => void>();
    private appshotUpdateListeners = new Set<(e: AppshotUpdateEvent) => void>();
    private disconnectListeners = new Set<() => void>();
    /** Alma is quitting: no new daemon may be spawned from a dying process. */
    private quitting = false;

    // -------- Public API --------

    isAvailable(): boolean {
        return process.platform === 'darwin' && resolveHelperBinary() !== null;
    }

    helperPath(): string | null {
        return resolveHelperBinary();
    }

    async ping(): Promise<{ version: string; uptime_s: number; pong: boolean }> {
        return this.call('ping') as Promise<{ version: string; uptime_s: number; pong: boolean }>;
    }

    async permissions(): Promise<{ accessibility: boolean; screen_recording: boolean }> {
        return this.call('permissions') as Promise<{ accessibility: boolean; screen_recording: boolean }>;
    }

    /** Triggers the macOS Accessibility permission dialog. Caller should poll
     * permissions() afterwards — the dialog is asynchronous. */
    async grant(): Promise<{ prompted: boolean; accessibility: boolean }> {
        return this.call('grant') as Promise<{ prompted: boolean; accessibility: boolean }>;
    }

    async apps(): Promise<{ apps: Array<{ bundle: string | null; name: string; pid: number; active: boolean }> }> {
        return this.call('apps') as Promise<{
            apps: Array<{ bundle: string | null; name: string; pid: number; active: boolean }>;
        }>;
    }

    async launchApp(bundle: string, activates = false) {
        return this.call('launch_app', { bundle, activates }) as Promise<{
            launched: boolean;
            activates: boolean;
            app: { bundle: string | null; name: string | null; pid: number };
        }>;
    }

    async listApps(args: { days?: number } = {}) {
        return this.call('list_apps', args) as Promise<{
            apps: Array<{
                bundle: string | null;
                name: string;
                pid: number | null;
                active: boolean;
                running: boolean;
                path: string | null;
                use_count: number | null;
                last_used_at: string | null;
            }>;
        }>;
    }

    async windows(args: { bundle?: string; pid?: number }) {
        return this.call('windows', args);
    }

    async snap(args: { bundle?: string; pid?: number; window_id?: number; depth?: number; interactive_only?: boolean }) {
        return this.call('snap', args);
    }

    async getAppState(args: GetAppStateArgs) {
        return this.call('get_app_state', args, SHOT_TIMEOUT_MS);
    }

    /**
     * Click an element by ref OR click at absolute pixel coordinates.
     * The two forms are distinguished by whether `ref` or `{x, y}` is present.
     */
    async click(args: ClickRefArgs | ClickPixelArgs) {
        return this.call('click', args);
    }

    async performSecondaryAction(args: { ref?: string; x?: number; y?: number; pid?: number; show_cursor?: boolean }) {
        return this.call('perform_secondary_action', args);
    }

    async drag(args: DragArgs) {
        return this.call('drag', args);
    }

    async type(ref: string, text: string, replace = true, showCursor = true) {
        return this.call('type', { ref, text, replace, show_cursor: showCursor });
    }

    async typeText(args: TypeTextArgs) {
        return this.call('type_text', args);
    }

    async press(ref: string, key: string, showCursor = true) {
        return this.call('press', { ref, key, show_cursor: showCursor });
    }

    async pressKey(combo: string, pid?: number) {
        return this.call('press_key', { key: combo, pid });
    }

    /** Codex parity: select text (or place the cursor beside it) in an editable element. */
    async selectText(args: { ref: string; text: string; prefix?: string; suffix?: string; selection_type?: 'text' | 'cursor_before' | 'cursor_after' }) {
        return this.call('select_text', args);
    }

    async setValue(ref: string, value: string | number | boolean) {
        return this.call('set_value', { ref, value });
    }

    async scroll(ref: string, direction: 'up' | 'down' | 'left' | 'right', pages = 1, showCursor = true) {
        return this.call('scroll', { ref, direction, pages, show_cursor: showCursor });
    }

    async lens(enabled?: boolean) {
        return this.call('lens', enabled === undefined ? {} : { enabled });
    }

    async raise(args: { bundle?: string; pid?: number; window_id?: number }) {
        return this.call('raise', args);
    }

    /** Window screenshot (by window id, or the first window of a bundle/pid). */
    async shot(args: { window_id?: number; bundle?: string; pid?: number; out: string; max_width?: number }): Promise<{
        path: string;
        width: number;
        height: number;
        /** Agent's last action point as 0…1 fractions of this capture, when it falls inside. */
        cursor?: { x: number; y: number };
    }> {
        return this.call('shot', args, SHOT_TIMEOUT_MS) as Promise<{ path: string; width: number; height: number; cursor?: { x: number; y: number } }>;
    }

    /**
     * Full-display screenshot. Capture + JPEG encode happen inside the daemon
     * process, so the Electron main process never blocks on the screen grab or
     * the encode. Used by the Activity Recorder (see activityRecorderService).
     * `quality` is 0.0–1.0 JPEG compression factor.
     */
    /**
     * Human remote control from the phone (`/ws/screen`): posts through the
     * global HID tap and moves the real cursor on purpose. Coordinates are
     * 0…1 fractions of the display's bounds.
     */
    async remoteInput(args: RemoteInputArgs): Promise<{ ok: boolean; display: { id: number; width: number; height: number } }> {
        return this.call('remote_input', args) as Promise<{ ok: boolean; display: { id: number; width: number; height: number } }>;
    }

    /** Every ordinary on-screen window, front to back, for the phone's window picker. */
    async screenWindows(args: { icons?: boolean; thumb_width?: number } = {}): Promise<{ windows: ScreenWindowRow[] }> {
        return this.call('screen_windows', args, 8000) as Promise<{ windows: ScreenWindowRow[] }>;
    }

    /** One window alone as a JPEG, and where it sits now (remote control of a single window). */
    async shotWindow(args: { out: string; window_id: number; max_width?: number; quality?: number }): Promise<ShotWindowResult> {
        return this.call('shot_window', args, SHOT_TIMEOUT_MS) as Promise<ShotWindowResult>;
    }

    async focusWindow(windowId: number): Promise<{ ok: boolean }> {
        return this.call('focus_window', { window_id: windowId }, 5000) as Promise<{ ok: boolean }>;
    }

    /** Whether the Mac's session sits behind the lock screen. */
    async sessionState(wake = false): Promise<{ locked: boolean }> {
        return this.call('session_state', wake ? { wake: true } : {}, 3000) as Promise<{ locked: boolean }>;
    }

    async lockScreen(): Promise<{ ok: boolean }> {
        return this.call('lock_screen', {}, 5000) as Promise<{ ok: boolean }>;
    }

    /**
     * Unlock from the phone: the helper wakes the display and puts the
     * password into loginwindow. The password is passed through, never
     * stored or logged.
     */
    async unlockScreen(password: string): Promise<{ ok: boolean; outcome: 'unlocked' | 'not_locked' | 'still_locked'; locked: boolean }> {
        return this.call('unlock_screen', { password }, 20_000) as Promise<{ ok: boolean; outcome: 'unlocked' | 'not_locked' | 'still_locked'; locked: boolean }>;
    }

    async shotDisplay(args: {
        out: string;
        max_width?: number;
        display_id?: number;
        quality?: number;
    }): Promise<{ path: string; width: number; height: number; cursor?: { x: number; y: number } }> {
        return this.call('shot_display', args, SHOT_TIMEOUT_MS) as Promise<{ path: string; width: number; height: number; cursor?: { x: number; y: number } }>;
    }

    // --- Appshots --------------------------------------------------------
    // Mirror of Codex's "double-modifier hotkey to attach the frontmost
    // window" feature. The Swift daemon owns the CGEventTap and the
    // ScreenCaptureKit shot; the manager exposes a typed JS surface.

    /**
     * Start or switch the bare-modifier hotkey monitor. Pass `null` to
     * disable. Calling subscribes the connection to `appshot.monitor`
     * events — listeners attached via `onAppshotMonitorEvent` fire on
     * each `ready` / `down`. The daemon stops the CGEventTap once no
     * connection is subscribed.
     */
    async appshotMonitorStart(hotkey: AppshotHotkey | null) {
        return this.call('appshot_monitor_start', { hotkey: hotkey ?? '' }) as Promise<{
            started: boolean;
            hotkey: AppshotHotkey | null;
            supported: boolean;
            error: string | null;
        }>;
    }

    async appshotMonitorStop() {
        return this.call('appshot_monitor_stop') as Promise<{ stopped: boolean }>;
    }

    /** One-shot: returns metadata of the user's frontmost (non-Alma) window. */
    async appshotFrontmost(excludeBundleId?: string): Promise<AppshotFrontmostWindow> {
        return this.call('appshot_frontmost', { exclude_bundle_id: excludeBundleId }) as Promise<AppshotFrontmostWindow>;
    }

    /**
     * Capture the target window. Returns the screenshot path + an AX text
     * outline + the app metadata. Defaults to the *current* frontmost
     * window if no bundle/pid/window_id is provided.
     */
    async appshotCapture(args: { bundle?: string; pid?: number; window_id?: number; out_dir?: string; max_width?: number }): Promise<AppshotCaptureResult> {
        return this.call('appshot_capture', args, SHOT_TIMEOUT_MS) as Promise<AppshotCaptureResult>;
    }

    /** Subscribe to monitor events. Returns an unsubscriber. */
    onAppshotMonitorEvent(listener: (e: AppshotMonitorEvent) => void): () => void {
        this.appshotMonitorListeners.add(listener);
        return () => this.appshotMonitorListeners.delete(listener);
    }

    /** Subscribe to late capture updates (axText). Returns an unsubscriber. */
    onAppshotUpdateEvent(listener: (e: AppshotUpdateEvent) => void): () => void {
        this.appshotUpdateListeners.add(listener);
        return () => this.appshotUpdateListeners.delete(listener);
    }

    /**
     * Fires whenever the daemon socket drops (daemon crash, kill, or — once
     * the idle-shutdown guard for an armed monitor is in place — an unexpected
     * exit). Long-lived features like the Appshots hotkey monitor live INSIDE
     * the daemon process, so a drop silently kills them; subscribers use this
     * to re-arm on the next connection. Returns an unsubscriber.
     */
    onDisconnect(listener: () => void): () => void {
        this.disconnectListeners.add(listener);
        return () => this.disconnectListeners.delete(listener);
    }

    markQuitting() {
        this.quitting = true;
    }

    async shutdown(): Promise<void> {
        if (!this.sock && !this.child) return;
        try {
            await this.call('shutdown', {}, 2_000);
        } catch {
            // Expected: server exits mid-request.
        }
        this.teardown();
    }

    // -------- Internal --------

    private async call(cmd: Cmd, args: object = {}, timeoutMs = REQUEST_TIMEOUT_MS): Promise<unknown> {
        if (process.platform !== 'darwin') {
            throw new ComputerUseError({
                code: 'unsupported_platform',
                message: 'computer-use is macOS only (v1).',
            });
        }
        await this.ensureConnected();
        return this.send(cmd, args, timeoutMs);
    }

    private send(cmd: Cmd, args: object, timeoutMs: number): Promise<unknown> {
        return new Promise((resolve, reject) => {
            const id = randomBytes(8).toString('hex');
            const timer = setTimeout(() => {
                this.pending.delete(id);
                reject(
                    new ComputerUseError({
                        code: 'timeout',
                        message: `computer-use ${cmd} timed out after ${timeoutMs}ms`,
                    })
                );
                // The daemon answers one request per connection at a time, so a
                // call stuck inside the helper (a ScreenCaptureKit capture that
                // never returns) holds every later request on this connection
                // behind it. Drop the connection; the next call opens a fresh one.
                const s = this.sock;
                if (s && !s.destroyed) s.destroy();
            }, timeoutMs);
            this.pending.set(id, { resolve, reject, timer });
            const payload = JSON.stringify({ id, cmd, args }) + '\n';
            try {
                this.sock!.write(payload);
            } catch (err) {
                clearTimeout(timer);
                this.pending.delete(id);
                reject(err as Error);
            }
        });
    }

    private async ensureConnected(): Promise<void> {
        if (this.sock && !this.sock.destroyed) return;
        if (this.connecting) return this.connecting;
        if (this.quitting) {
            // A daemon spawned now would outlive this process, and macOS keeps
            // charging its permissions to the dead one (see adoptOrReplace).
            throw new ComputerUseError({ code: 'helper_stopped', message: 'Alma is quitting.' });
        }

        this.connecting = (async () => {
            const helper = resolveHelperBinary();
            if (!helper) {
                throw new ComputerUseError({
                    code: 'helper_missing',
                    message: 'Alma Computer Use helper not found. Run `pnpm build:computer-use` or reinstall Alma.',
                });
            }

            // Try an existing daemon first — another Alma window might have
            // already started one.
            try {
                await this.connectOnce();
                if (await this.adoptOrReplace()) return;
            } catch {
                /* fall through to spawn */
            }

            this.spawnDaemon(helper);

            // Wait for the socket to appear and accept connections. The helper
            // logs "daemon listening on …" when ready; we just poll the socket.
            const deadline = Date.now() + CONNECT_TIMEOUT_MS;
            let lastErr: unknown = null;
            while (Date.now() < deadline) {
                try {
                    await this.connectOnce();
                    return;
                } catch (e) {
                    lastErr = e;
                    await new Promise(r => setTimeout(r, 100));
                }
            }
            throw new ComputerUseError({
                code: 'helper_unreachable',
                message: `Failed to connect to computer-use daemon at ${this.socketPath}: ${String(lastErr)}`,
            });
        })().finally(() => {
            this.connecting = null;
        });

        return this.connecting;
    }

    /**
     * A daemon this process did not start may belong to an Alma that has since
     * quit — typically one spawned while the old version was quitting for an
     * update. macOS attributes the helper's Screen Recording and Accessibility
     * to the process that launched it, so such an orphan is refused (or hangs
     * inside ScreenCaptureKit) for good even though Alma itself holds both
     * grants: the phone's remote screen then never gets a frame. Keep a daemon
     * only when it has every permission Alma has; otherwise stop it so the
     * caller spawns one of our own. Returns true to keep the connection.
     */
    private async adoptOrReplace(): Promise<boolean> {
        if (this.child) return true;
        const appScreen = systemPreferences.getMediaAccessStatus('screen') === 'granted';
        const appAX = systemPreferences.isTrustedAccessibilityClient(false);
        if (!appScreen && !appAX) return true;
        let perms: { accessibility?: boolean; screen_recording?: boolean };
        try {
            perms = (await this.send('permissions', {}, 3_000)) as typeof perms;
        } catch {
            perms = {};
        }
        if ((!appScreen || perms.screen_recording) && (!appAX || perms.accessibility)) return true;
        process.stderr.write(`[computer-use] replacing a daemon this process did not start (screen=${perms.screen_recording} ax=${perms.accessibility})\n`);
        try {
            await this.send('shutdown', {}, 2_000);
        } catch {
            // Expected: the daemon exits mid-request.
        }
        this.sock?.destroy();
        this.sock = null;
        // Let it unlink its socket before ours binds the same path.
        await new Promise(r => setTimeout(r, 300));
        return false;
    }

    private connectOnce(): Promise<void> {
        return new Promise((resolve, reject) => {
            const s = createConnection({ path: this.socketPath });
            const onError = (err: Error) => {
                s.removeAllListeners();
                s.destroy();
                reject(err);
            };
            s.once('error', onError);
            s.once('connect', () => {
                s.removeListener('error', onError);
                this.sock = s;
                this.wireSocket(s);
                resolve();
            });
        });
    }

    private wireSocket(s: Socket) {
        s.on('data', chunk => {
            this.readBuffer = Buffer.concat([this.readBuffer, Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)]);
            let nl = this.readBuffer.indexOf(0x0a);
            while (nl !== -1) {
                const line = this.readBuffer.subarray(0, nl);
                this.readBuffer = this.readBuffer.subarray(nl + 1);
                if (line.length) this.handleLine(line);
                nl = this.readBuffer.indexOf(0x0a);
            }
        });
        s.on('close', () => {
            this.sock = null;
            const err = new ComputerUseError({
                code: 'helper_disconnected',
                message: 'computer-use daemon disconnected.',
            });
            for (const [id, p] of this.pending) {
                clearTimeout(p.timer);
                p.reject(err);
                this.pending.delete(id);
            }
            // Notify long-lived-feature owners (e.g. Appshots) that the daemon
            // — and anything living inside it, like the CGEventTap — is gone,
            // so they can re-arm on reconnect.
            for (const listener of this.disconnectListeners) {
                try {
                    listener();
                } catch (e) {
                    process.stderr.write(`[computer-use] disconnect listener threw: ${String(e)}\n`);
                }
            }
        });
        s.on('error', () => {
            // `close` follows; the cleanup happens there.
        });
    }

    private handleLine(line: Buffer) {
        const text = line.toString('utf8');
        // Server-push events carry `evt:true` — no `id` correlation.
        if (text.includes('"evt":true')) {
            let evt: WireEvent;
            try {
                evt = JSON.parse(text) as WireEvent;
            } catch {
                return;
            }
            if (evt.evt === true) {
                this.dispatchEvent(evt);
                return;
            }
        }
        let resp: WireResponse;
        try {
            resp = JSON.parse(text) as WireResponse;
        } catch {
            return;
        }
        const pending = this.pending.get(resp.id);
        if (!pending) return;
        clearTimeout(pending.timer);
        this.pending.delete(resp.id);
        if (resp.ok) {
            pending.resolve(resp.data);
        } else {
            pending.reject(new ComputerUseError(resp.error ?? { code: 'internal', message: 'unknown error' }));
        }
    }

    private dispatchEvent(evt: WireEvent) {
        if (evt.topic === 'appshot.monitor') {
            const payload = evt.payload as AppshotMonitorEvent;
            for (const listener of this.appshotMonitorListeners) {
                try {
                    listener(payload);
                } catch (e) {
                    process.stderr.write(`[computer-use] appshot listener threw: ${String(e)}\n`);
                }
            }
        } else if (evt.topic === 'appshot.update') {
            const payload = evt.payload as AppshotUpdateEvent;
            for (const listener of this.appshotUpdateListeners) {
                try {
                    listener(payload);
                } catch (e) {
                    process.stderr.write(`[computer-use] appshot.update listener threw: ${String(e)}\n`);
                }
            }
        }
    }

    private spawnDaemon(binary: string) {
        try {
            const child = spawn(binary, ['daemon', '--socket', this.socketPath, '--idle-seconds', String(CU_DAEMON_IDLE_SECONDS)], {
                stdio: ['ignore', 'pipe', 'pipe'],
                detached: false,
            });
            // Pipe daemon stderr to main log for debugging; keep stdout for future.
            child.stderr?.on('data', (buf: Buffer) => {
                process.stderr.write(buf);
            });
            child.on('exit', (code, sig) => {
                if (this.child === child) this.child = null;
                if (code !== 0 && code !== null) {
                    process.stderr.write(`[computer-use] daemon exited code=${code} sig=${sig}\n`);
                }
            });
            this.child = child;
        } catch (e) {
            throw new ComputerUseError({
                code: 'spawn_failed',
                message: `Failed to spawn computer-use daemon: ${String(e)}`,
            });
        }
    }

    private teardown() {
        for (const [id, p] of this.pending) {
            clearTimeout(p.timer);
            p.reject(new ComputerUseError({ code: 'helper_stopped', message: 'daemon stopped.' }));
            this.pending.delete(id);
        }
        try {
            this.sock?.destroy();
        } catch {
            /* empty */
        }
        this.sock = null;
        try {
            this.child?.kill('SIGTERM');
        } catch {
            /* empty */
        }
        this.child = null;
    }
}

export const computerUseManager = new ComputerUseManager();

// Tear down on app quit so we don't leak a daemon when the user closes Alma.
if (app && typeof app.on === 'function') {
    app.on('before-quit', () => {
        computerUseManager.markQuitting();
        computerUseManager.shutdown().catch(() => {});
    });
}
