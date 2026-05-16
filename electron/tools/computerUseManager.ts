import { app } from 'electron';
import { spawn, type ChildProcess } from 'node:child_process';
import { createConnection, type Socket } from 'node:net';
import { existsSync, mkdirSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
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
    // Must match computer-use/src/main.swift defaultSocketPath().
    // userData == ~/Library/Application Support/Alma on macOS.
    const base = app.isReady() ? app.getPath('userData') : path.join(os.homedir(), 'Library', 'Application Support', 'Alma');
    mkdirSync(base, { recursive: true });
    return path.join(base, 'computer-use.sock');
}

// -----------------------------------------------------------------------------
// Manager
// -----------------------------------------------------------------------------

const CONNECT_TIMEOUT_MS = 4_000;
const REQUEST_TIMEOUT_MS = 20_000;
const SHOT_TIMEOUT_MS = 30_000;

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
    | 'scroll'
    | 'raise'
    | 'shot'
    | 'lens'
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
    input_method?: 'auto' | 'unicode' | 'clipboard' | 'ax';
    show_cursor?: boolean;
}

class ComputerUseManager {
    private child: ChildProcess | null = null;
    private sock: Socket | null = null;
    private connecting: Promise<void> | null = null;
    private pending = new Map<string, Pending>();
    private readBuffer = Buffer.alloc(0);
    private socketPath = defaultSocketPath();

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
        return this.call('click', args as Record<string, unknown>);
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

    async shot(args: { window_id?: number; bundle?: string; pid?: number; out: string; max_width?: number }) {
        return this.call('shot', args, SHOT_TIMEOUT_MS);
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

    private async call(cmd: Cmd, args: Record<string, unknown> = {}, timeoutMs = REQUEST_TIMEOUT_MS): Promise<unknown> {
        if (process.platform !== 'darwin') {
            throw new ComputerUseError({
                code: 'unsupported_platform',
                message: 'computer-use is macOS only (v1).',
            });
        }
        await this.ensureConnected();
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
                return;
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
            this.readBuffer = Buffer.concat([this.readBuffer, chunk]);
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
        });
        s.on('error', () => {
            // `close` follows; the cleanup happens there.
        });
    }

    private handleLine(line: Buffer) {
        let resp: WireResponse;
        try {
            resp = JSON.parse(line.toString('utf8')) as WireResponse;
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

    private spawnDaemon(binary: string) {
        try {
            const child = spawn(binary, ['daemon', '--socket', this.socketPath, '--idle-seconds', '900'], {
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
        computerUseManager.shutdown().catch(() => {});
    });
}
