/**
 * Android emulators on this computer, for `/ws/simulator/android:<avd>`
 * (simulator-live.ts): the same live screen and remote control the iOS
 * Simulator gets, on the same wire, so every client that can show an iOS
 * simulator can show an Android emulator too.
 *
 * Everything goes through the emulator's own gRPC controller
 * (`$ANDROID_SDK/emulator/lib/emulator_controller.proto`, loaded from the
 * installed SDK so it always matches the emulator): it pushes a frame each
 * time the screen changes, takes multi-touch, takes keys as USB HID usages
 * (exactly what the clients send) and DOM key names for the device buttons.
 * An emulator Alma boots runs headless (`-no-window`), as a simulator does;
 * one the user started is used as it is, found through the discovery file
 * every emulator writes (its gRPC port and token).
 *
 * Works wherever the Android emulator does — macOS, Windows and Linux — not
 * only where iOS simulators do.
 */

import { type ChildProcessWithoutNullStreams, execFile, spawn } from 'node:child_process';
import { closeSync, existsSync, openSync, readdirSync, readFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type * as GrpcJs from '@grpc/grpc-js';
import { frac, JPEG_MAX_EDGE, MAX_FPS, modsOf, num, phaseOf, type SimulatorDriver, type SimulatorDriverEvents, TEXT_MAX_CHARS } from './simulator-driver';

export const ANDROID_ID_PREFIX = 'android:';
const AVD_NAME = /^[A-Za-z0-9._-]{1,128}$/;

export function isAndroidEmulatorId(id: string): boolean {
    return id.startsWith(ANDROID_ID_PREFIX) && AVD_NAME.test(id.slice(ANDROID_ID_PREFIX.length));
}

export interface AndroidEmulatorDevice {
    /** `android:<avd name>`: the simulator id on the wire. */
    udid: string;
    name: string;
    /** 'Booted' while it runs, as simctl says it. */
    state: string;
    runtime: string;
    family: 'Android';
    platform: 'android';
    tablet: boolean;
}

const BOOT_TIMEOUT_MS = 240_000;
const DISCOVERY_TIMEOUT_MS = 60_000;
const MAX_PRESSURE = 0x400;
const USB_PAGE = 0x070000;

// API level → Android version, for the picker.
const ANDROID_VERSIONS: Record<number, string> = {
    21: '5.0',
    22: '5.1',
    23: '6',
    24: '7.0',
    25: '7.1',
    26: '8.0',
    27: '8.1',
    28: '9',
    29: '10',
    30: '11',
    31: '12',
    32: '12L',
    33: '13',
    34: '14',
    35: '15',
    36: '16',
    37: '17',
};

// ---- SDK and AVDs ----

const exe = (name: string) => (process.platform === 'win32' ? `${name}.exe` : name);

function sdkCandidates(): string[] {
    const home = os.homedir();
    const list = [process.env.ANDROID_HOME, process.env.ANDROID_SDK_ROOT];
    if (process.platform === 'darwin') list.push(path.join(home, 'Library', 'Android', 'sdk'));
    else if (process.platform === 'win32') list.push(path.join(process.env.LOCALAPPDATA || path.join(home, 'AppData', 'Local'), 'Android', 'Sdk'));
    else list.push(path.join(home, 'Android', 'Sdk'), path.join(home, 'Android', 'sdk'));
    return list.filter((p): p is string => !!p);
}

/** The Android SDK with an emulator in it, or null. */
export function androidSdkRoot(): string | null {
    return sdkCandidates().find(root => existsSync(path.join(root, 'emulator', exe('emulator')))) ?? null;
}

function avdHome(): string {
    if (process.env.ANDROID_AVD_HOME) return process.env.ANDROID_AVD_HOME;
    const user = process.env.ANDROID_USER_HOME || process.env.ANDROID_EMULATOR_HOME || path.join(os.homedir(), '.android');
    return path.join(user, 'avd');
}

function readIni(file: string): Record<string, string> {
    const out: Record<string, string> = {};
    let text: string;
    try {
        text = readFileSync(file, 'utf8');
    } catch {
        return out;
    }
    for (const line of text.split(/\r?\n/)) {
        const i = line.indexOf('=');
        if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    return out;
}

interface Avd {
    name: string;
    displayName: string;
    api: number | null;
    /** The panel in pixels, portrait. */
    width: number;
    height: number;
    density: number;
    /** A hardware keyboard: without one the emulator drops every gRPC key event. */
    keyboard: boolean;
}

function readAvd(name: string): Avd | null {
    const home = avdHome();
    const pointer = readIni(path.join(home, `${name}.ini`));
    const dir = pointer.path && existsSync(pointer.path) ? pointer.path : path.join(home, `${name}.avd`);
    if (!existsSync(dir)) return null;
    const cfg = readIni(path.join(dir, 'config.ini'));
    const api = /android-(\d+)/.exec(cfg['image.sysdir.1'] ?? pointer.target ?? '')?.[1];
    const width = Number(cfg['hw.lcd.width']) || 1080;
    const height = Number(cfg['hw.lcd.height']) || 2400;
    return {
        name,
        displayName: cfg['avd.ini.displayname'] || name.replace(/_/g, ' '),
        api: api ? Number(api) : null,
        width: Math.min(width, height),
        height: Math.max(width, height),
        density: Number(cfg['hw.lcd.density']) || 420,
        keyboard: cfg['hw.keyboard'] === 'yes',
    };
}

function listAvds(): Avd[] {
    let names: string[];
    try {
        names = readdirSync(avdHome())
            .filter(f => f.endsWith('.ini'))
            .map(f => f.slice(0, -4));
    } catch {
        return [];
    }
    return names.filter(n => AVD_NAME.test(n)).flatMap(n => readAvd(n) ?? []);
}

// ---- running emulators ----

interface Running {
    pid: number;
    avd: string;
    serialPort: number;
    grpcPort: number;
    token: string | null;
}

/** Where every running emulator leaves a pid_<pid>.ini with its ports (the emulator's own discovery). */
function discoveryDirs(): string[] {
    const home = os.homedir();
    const dirs: string[] = [];
    if (process.platform === 'darwin') dirs.push(path.join(home, 'Library', 'Caches', 'TemporaryItems', 'avd', 'running'));
    else if (process.platform === 'win32') dirs.push(path.join(process.env.LOCALAPPDATA || path.join(home, 'AppData', 'Local'), 'Temp', 'avd', 'running'));
    else {
        if (process.env.XDG_RUNTIME_DIR) dirs.push(path.join(process.env.XDG_RUNTIME_DIR, 'avd', 'running'));
        dirs.push(path.join(os.tmpdir(), `android-${os.userInfo().username}`, 'avd', 'running'));
    }
    return dirs;
}

function alive(pid: number): boolean {
    try {
        process.kill(pid, 0);
        return true;
    } catch (e) {
        return (e as NodeJS.ErrnoException).code === 'EPERM';
    }
}

function runningEmulators(): Running[] {
    const out: Running[] = [];
    for (const dir of discoveryDirs()) {
        let files: string[];
        try {
            files = readdirSync(dir);
        } catch {
            continue;
        }
        for (const f of files) {
            const m = /^pid_(\d+)\.ini$/.exec(f);
            if (!m || !alive(Number(m[1]))) continue;
            const ini = readIni(path.join(dir, f));
            const grpcPort = Number(ini['grpc.port']);
            if (!ini['avd.name'] || !grpcPort) continue;
            out.push({ pid: Number(m[1]), avd: ini['avd.name'], serialPort: Number(ini['port.serial']) || 0, grpcPort, token: ini['grpc.token'] || null });
        }
    }
    return out;
}

const runningAvd = (name: string) => runningEmulators().find(r => r.avd === name);

/** The Android emulators this computer can run, running ones first. */
export async function listAndroidEmulators(): Promise<AndroidEmulatorDevice[]> {
    if (!androidSdkRoot()) return [];
    const running = new Set(runningEmulators().map(r => r.avd));
    return listAvds()
        .map(a => ({
            udid: `${ANDROID_ID_PREFIX}${a.name}`,
            name: a.displayName,
            state: running.has(a.name) ? 'Booted' : 'Shutdown',
            runtime: a.api ? `Android ${ANDROID_VERSIONS[a.api] ?? `API ${a.api}`}` : 'Android',
            family: 'Android' as const,
            platform: 'android' as const,
            tablet: (a.width / a.density) * 160 >= 600,
        }))
        .sort((a, b) => Number(b.state === 'Booted') - Number(a.state === 'Booted') || a.name.localeCompare(b.name));
}

// ---- gRPC ----

type Grpc = typeof GrpcJs;
type UnaryMethod = (request: unknown, meta: GrpcJs.Metadata, options: GrpcJs.CallOptions, done: (err: Error | null, res: unknown) => void) => void;
interface ControllerClient extends GrpcJs.Client {
    [method: string]: unknown;
    streamScreenshot(request: unknown, meta: GrpcJs.Metadata): GrpcJs.ClientReadableStream<ScreenshotImage>;
}
/** One `Image` off `streamScreenshot`, as proto-loader hands it over. */
interface ScreenshotImage {
    format?: { width?: number; height?: number; rotation?: { rotation?: string } };
    image?: Buffer;
}

/** `getStatus`, the parts read here. */
interface EmulatorStatus {
    booted?: boolean;
    hardwareConfig?: { entry?: { key: string; value: string }[] };
    platformConfig?: Record<string, string>;
}

interface Controller {
    client: ControllerClient;
    meta: GrpcJs.Metadata;
    call<T = unknown>(method: string, request: Record<string, unknown>, timeoutMs?: number): Promise<T>;
}

let controllerCtor: { root: string; grpc: Grpc; ctor: new (address: string, creds: GrpcJs.ChannelCredentials) => ControllerClient } | null = null;

async function loadController(root: string) {
    if (controllerCtor?.root === root) return controllerCtor;
    const grpc = await import('@grpc/grpc-js');
    const loader = await import('@grpc/proto-loader');
    const lib = path.join(root, 'emulator', 'lib');
    const proto = path.join(lib, 'emulator_controller.proto');
    if (!existsSync(proto)) throw new Error('This Android emulator is too old: update it in Android Studio’s SDK Manager');
    const def = await loader.load(proto, { keepCase: true, longs: Number, enums: String, defaults: true, includeDirs: [lib] });
    const pkg = grpc.loadPackageDefinition(def) as {
        android?: { emulation?: { control?: { EmulatorController?: NonNullable<typeof controllerCtor>['ctor'] } } };
    };
    const ctor = pkg.android?.emulation?.control?.EmulatorController;
    if (!ctor) throw new Error('The emulator’s gRPC description has no EmulatorController');
    controllerCtor = { root, grpc, ctor };
    return controllerCtor;
}

async function connect(root: string, r: Running): Promise<Controller> {
    const { grpc, ctor } = await loadController(root);
    const client = new ctor(`127.0.0.1:${r.grpcPort}`, grpc.credentials.createInsecure());
    const meta = new grpc.Metadata();
    if (r.token) meta.set('authorization', `Bearer ${r.token}`);
    return {
        client,
        meta,
        call: (method, request, timeoutMs = 10_000) =>
            new Promise((resolve, reject) => {
                (client[method] as UnaryMethod).call(client, request, meta, { deadline: Date.now() + timeoutMs }, (err: Error | null, res: unknown) =>
                    err ? reject(err) : resolve(res as never)
                );
            }),
    };
}

const grpcMessage = (e: unknown) => {
    const err = e as { code?: number; details?: string; message?: string };
    // 16 UNAUTHENTICATED / 7 PERMISSION_DENIED: started by Android Studio with its own keys.
    if (err?.code === 16 || err?.code === 7)
        return 'This emulator was started by Android Studio and won’t take remote control. Close it there and open it from here.';
    return err?.details || err?.message || String(e);
};

// ---- boot and shut down ----

const booting = new Map<string, Promise<Running>>();

function waitFor<T>(
    what: string,
    timeoutMs: number,
    poll: () => Promise<T | null | undefined> | T | null | undefined,
    failed?: () => string | null
): Promise<T> {
    const until = Date.now() + timeoutMs;
    return new Promise((resolve, reject) => {
        const tick = async () => {
            const why = failed?.();
            if (why) return reject(new Error(why));
            try {
                const v = await poll();
                if (v) return resolve(v);
            } catch {
                // not yet
            }
            if (Date.now() > until) return reject(new Error(`Timed out waiting for ${what}`));
            setTimeout(tick, 700);
        };
        void tick();
    });
}

function tail(file: string): string {
    try {
        const lines = readFileSync(file, 'utf8')
            .split(/\r?\n/)
            .filter(l => /ERROR|FATAL|error:/i.test(l));
        return (
            lines
                .slice(-2)
                .join(' ')
                .replace(/^.*?(ERROR|FATAL)\s*\|?\s*/i, '') || ''
        );
    } catch {
        return '';
    }
}

/** Starts the AVD headless (unless it runs already) and waits until Android has booted. */
export function bootAndroidEmulator(name: string): Promise<Running> {
    const pending = booting.get(name);
    if (pending) return pending;
    const run = (async () => {
        const root = androidSdkRoot();
        if (!root) throw new Error('No Android SDK with an emulator on this computer');
        if (!readAvd(name)) throw new Error(`No Android Virtual Device named ${name}`);
        let r = runningAvd(name);
        let exited: string | null = null;
        if (!r) {
            const log = path.join(os.tmpdir(), `alma-emulator-${name}.log`);
            const fd = openSync(log, 'w');
            const child = spawn(
                path.join(root, 'emulator', exe('emulator')),
                ['-avd', name, '-no-window', '-no-audio', '-no-boot-anim', '-grpc-use-token', '-feature', '-Vulkan'],
                { detached: true, stdio: ['ignore', fd, fd], env: { ...process.env, ANDROID_SDK_ROOT: root, ANDROID_HOME: root } }
            );
            closeSync(fd);
            child.on('exit', code => {
                exited = tail(log) || `The emulator exited with ${code}`;
            });
            child.unref();
            r = await waitFor(
                'the emulator to start',
                DISCOVERY_TIMEOUT_MS,
                () => runningAvd(name),
                () => exited
            );
        }
        const c = await connect(root, r);
        try {
            await waitFor(
                'Android to boot',
                BOOT_TIMEOUT_MS,
                async () => (await c.call<EmulatorStatus>('getStatus', {}, 5_000))?.booted === true,
                () => exited ?? (alive(r!.pid) ? null : 'The emulator exited')
            );
        } finally {
            c.client.close();
        }
        return r;
    })();
    booting.set(name, run);
    void run.finally(() => booting.delete(name)).catch(() => undefined);
    return run;
}

/**
 * go-bridge(b96): the Go server boots the AVD itself and shares only this
 * map with the live view. A boot already in progress is joined; otherwise
 * the AVD's entry is a promise Go settles (`settle(null)` once Android has
 * booted, or the reason it did not), so the live view never starts a
 * second emulator. An entry Go never settles gives up after the longest
 * boot.
 */
export function claimAndroidBoot(name: string): { pending: Promise<Running> } | { settle: (error: string | null) => string | null } {
    const pending = booting.get(name);
    if (pending) return { pending };
    let settle!: (error: string | null) => string | null;
    const run = new Promise<Running>((resolve, reject) => {
        const timer = setTimeout(() => settle('Timed out waiting for Android to boot'), DISCOVERY_TIMEOUT_MS + BOOT_TIMEOUT_MS + 30_000);
        timer.unref?.();
        settle = error => {
            clearTimeout(timer);
            const r = error ? undefined : runningAvd(name);
            const why = r ? null : error || 'The emulator exited';
            if (r) resolve(r);
            else reject(new Error(why!));
            return why;
        };
    });
    booting.set(name, run);
    void run.finally(() => booting.delete(name)).catch(() => undefined);
    return { settle };
}

export async function shutdownAndroidEmulator(name: string): Promise<void> {
    const r = runningAvd(name);
    const root = androidSdkRoot();
    if (!r || !root) return;
    const c = await connect(root, r);
    try {
        await c.call('setVmState', { state: 'SHUTDOWN' }, 5_000);
    } catch {
        process.kill(r.pid);
    } finally {
        c.client.close();
    }
    await waitFor('the emulator to stop', 30_000, () => !alive(r.pid)).catch(() => {
        try {
            process.kill(r.pid, 'SIGKILL');
        } catch {
            // already gone
        }
    });
}

function adb(root: string, r: Running, args: string[]): Promise<string> {
    return new Promise((resolve, reject) => {
        execFile(path.join(root, 'platform-tools', exe('adb')), ['-s', `emulator-${r.serialPort}`, ...args], { timeout: 15_000 }, (err, stdout, stderr) =>
            err ? reject(new Error(String(stderr || err.message).trim())) : resolve(stdout)
        );
    });
}

/**
 * One `adb shell` kept open for `input keyevent`: it works on every AVD (the
 * gRPC keys need one with a hardware keyboard, and even then Recents does
 * nothing), and a shell already open saves adb's start-up on each press.
 * Only numbers ever go in.
 */
class DeviceShell {
    private child: ChildProcessWithoutNullStreams | null = null;
    constructor(
        private readonly root: string,
        private readonly r: Running
    ) {}

    run(command: string): void {
        if (!/^[a-z ]+[0-9 ]*$/.test(command)) return;
        if (!this.child || this.child.exitCode !== null || this.child.killed) {
            this.child = spawn(path.join(this.root, 'platform-tools', exe('adb')), ['-s', `emulator-${this.r.serialPort}`, 'wait-for-device', 'shell'], {
                stdio: 'pipe',
            });
            // Just booted, adb may not have the device yet: what is written meanwhile waits in stdin.
            this.child.on('error', () => undefined);
            this.child.stdout.resume();
            this.child.stderr.resume();
        }
        this.child.stdin.write(`${command}\n`);
    }

    close(): void {
        this.child?.stdin.end();
        this.child?.kill();
        this.child = null;
    }
}

// ---- the driver ----

// Android's key codes for the device's buttons.
const BUTTON_KEYCODES: Record<string, number> = { home: 3, back: 4, switcher: 187, lock: 26, side: 26, volumeUp: 24, volumeDown: 25 };
const KEYCODE_PASTE = 279;

/** A HID keyboard usage → Android's key code, for an AVD without a keyboard. */
function androidKeycode(usage: number): number | null {
    if (usage >= 4 && usage <= 29) return 29 + usage - 4; // a…z
    if (usage >= 30 && usage <= 38) return 8 + usage - 30; // 1…9
    if (usage >= 58 && usage <= 69) return 131 + usage - 58; // F1…F12
    const map: Record<number, number> = {
        39: 7,
        40: 66,
        41: 111,
        42: 67,
        43: 61,
        44: 62,
        45: 69,
        46: 70,
        47: 71,
        48: 72,
        49: 73,
        51: 74,
        52: 75,
        53: 68,
        54: 55,
        55: 56,
        56: 76,
        74: 122,
        75: 92,
        76: 112,
        77: 123,
        78: 93,
        79: 22,
        80: 21,
        81: 20,
        82: 19,
        224: 113,
        225: 59,
        226: 57,
        227: 117,
        228: 114,
        229: 60,
        230: 58,
        231: 118,
    };
    return map[usage] ?? null;
}

type Rotation = 'PORTRAIT' | 'LANDSCAPE' | 'REVERSE_PORTRAIT' | 'REVERSE_LANDSCAPE';
// A quarter turn left (counter-clockwise), as Simulator.app's ⌘←; right is the other way.
const TURN_LEFT: Record<Rotation, Rotation> = {
    PORTRAIT: 'LANDSCAPE',
    LANDSCAPE: 'REVERSE_PORTRAIT',
    REVERSE_PORTRAIT: 'REVERSE_LANDSCAPE',
    REVERSE_LANDSCAPE: 'PORTRAIT',
};
const TURN_RIGHT: Record<Rotation, Rotation> = {
    PORTRAIT: 'REVERSE_LANDSCAPE',
    REVERSE_LANDSCAPE: 'REVERSE_PORTRAIT',
    REVERSE_PORTRAIT: 'LANDSCAPE',
    LANDSCAPE: 'PORTRAIT',
};
// The device's z-axis angle for each, as the emulator's own rotate buttons set it.
const ROTATION_Z: Record<Rotation, number> = { PORTRAIT: 0, LANDSCAPE: 90, REVERSE_PORTRAIT: 180, REVERSE_LANDSCAPE: -90 };

interface Raw {
    rgba: Buffer;
    width: number;
    height: number;
}

export function createAndroidDriver(id: string, ev: SimulatorDriverEvents): SimulatorDriver {
    const avdName = id.slice(ANDROID_ID_PREFIX.length);
    let closed = false;
    let quality = 0.7;
    let root: string | null = null;
    let running: Running | null = null;
    let ctl: Controller | null = null;
    let stream: GrpcJs.ClientReadableStream<ScreenshotImage> | null = null;
    let live = false;
    let avd: Avd | null = null;
    let rotation: Rotation = 'PORTRAIT';
    // The rotation last asked for, until a frame shows it: a second turn
    // before the picture catches up goes on from there, not from the old one.
    let turningTo: Rotation | null = null;
    let fingers = 0;
    let shell: DeviceShell | null = null;
    let tablet = false;
    let shown = { w: 0, h: 0 };

    // ---- frames: the newest raw frame wins, JPEG-encoded off the main thread ----
    let latest: Raw | null = null;
    let encoding = false;
    let lastEncodeAt = 0;
    let lastJpeg: { jpeg: Buffer; width: number; height: number } | null = null;
    let canvas: { w: number; h: number; c: import('@napi-rs/canvas').Canvas } | null = null;

    const encode = async () => {
        if (encoding || closed) return;
        encoding = true;
        try {
            const { createCanvas } = await import('@napi-rs/canvas');
            while (latest && !closed) {
                const wait = lastEncodeAt + 1000 / MAX_FPS - Date.now();
                if (wait > 0) await new Promise(r => setTimeout(r, wait));
                const raw = latest;
                latest = null;
                lastEncodeAt = Date.now();
                if (!canvas || canvas.w !== raw.width || canvas.h !== raw.height)
                    canvas = { w: raw.width, h: raw.height, c: createCanvas(raw.width, raw.height) };
                const ctx = canvas.c.getContext('2d');
                const data = ctx.createImageData(raw.width, raw.height);
                data.data.set(raw.rgba.subarray(0, raw.width * raw.height * 4));
                ctx.putImageData(data, 0, 0);
                const jpeg = await canvas.c.encode('jpeg', Math.round(quality * 100));
                if (closed) return;
                lastJpeg = { jpeg, width: raw.width, height: raw.height };
                ev.frame(jpeg, raw.width, raw.height);
            }
        } catch (e) {
            ev.error(`Can't encode the emulator's screen: ${e instanceof Error ? e.message : String(e)}`);
        } finally {
            encoding = false;
        }
    };

    const onImage = (img: ScreenshotImage) => {
        const width = Number(img?.format?.width) || 0;
        const height = Number(img?.format?.height) || 0;
        const rgba: Buffer | undefined = img?.image;
        const r = img?.format?.rotation?.rotation;
        if (r && r in TURN_LEFT) {
            // A half turn (landscape to the other landscape) passes through
            // portrait for a moment: that frame would flip the window and back.
            if (turningTo && r !== rotation && r !== turningTo) return;
            rotation = r as Rotation;
            if (rotation === turningTo) turningTo = null;
        }
        if (!width || !height || !rgba || rgba.length < width * height * 4) {
            // The display is off or not up yet.
            if (live) return;
            ev.status('waiting');
            return;
        }
        if (shown.w !== width || shown.h !== height) {
            shown = { w: width, h: height };
            // The screen in dp, turned the way it is shown.
            const a = avd!;
            const landscape = width > height;
            const pxW = landscape ? a.height : a.width;
            const pxH = landscape ? a.width : a.height;
            ev.viewport({ width: Math.round((pxW * 160) / a.density), height: Math.round((pxH * 160) / a.density), pixelWidth: width, pixelHeight: height });
        }
        if (!live) {
            live = true;
            ev.status('live');
        }
        latest = { rgba, width, height };
        void encode();
    };

    const startStream = () => {
        if (closed || !ctl) return;
        const call: GrpcJs.ClientReadableStream<ScreenshotImage> = ctl.client.streamScreenshot(
            { format: 'RGBA8888', width: JPEG_MAX_EDGE, height: JPEG_MAX_EDGE, display: 0 },
            ctl.meta
        );
        stream = call;
        call.on('data', onImage);
        call.on('error', (e: { code?: number }) => {
            if (stream !== call || closed) return;
            stream = null;
            // 1 CANCELLED is ours.
            if (e?.code === 1) return;
            if (running && !alive(running.pid)) {
                ev.status('gone');
                return;
            }
            if (e?.code === 16 || e?.code === 7) {
                ev.status('error', { error: grpcMessage(e) });
                return;
            }
            setTimeout(startStream, 1_000);
        });
        call.on('end', () => {
            if (stream !== call || closed) return;
            stream = null;
            if (running && !alive(running.pid)) ev.status('gone');
            else setTimeout(startStream, 1_000);
        });
    };

    const fail = (e: unknown) => ev.error(grpcMessage(e));
    // One after another: separate calls race, and a tap's up can beat its down, "hi" come out "ih".
    let queue: Promise<unknown> = Promise.resolve();
    const call = (method: string, req: Record<string, unknown>) => {
        const c = ctl;
        if (c) queue = queue.then(() => c.call(method, req).catch(fail));
    };

    // ---- input ----

    /**
     * A fraction of the picture → the panel's own pixels, which is what touches
     * are in whichever way the device is turned: the picture is the panel
     * turned by `rotation`, so this turns the point back.
     */
    const point = (fx: number, fy: number) => {
        const W = avd!.width - 1;
        const H = avd!.height - 1;
        const [x, y] =
            rotation === 'LANDSCAPE'
                ? [(1 - fy) * W, fx * H]
                : rotation === 'REVERSE_LANDSCAPE'
                  ? [fy * W, (1 - fx) * H]
                  : rotation === 'REVERSE_PORTRAIT'
                    ? [(1 - fx) * W, (1 - fy) * H]
                    : [fx * W, fy * H];
        return { x: Math.round(x), y: Math.round(y) };
    };

    const touch = (msg: Record<string, unknown>) => {
        const phase = phaseOf(msg.phase);
        const pressure = phase === 'up' ? 0 : MAX_PRESSURE;
        const touches = [{ ...point(frac(msg.x), frac(msg.y)), identifier: 0, pressure, expiration: 'NEVER_EXPIRE' }];
        if (typeof msg.x2 === 'number') touches.push({ ...point(frac(msg.x2), frac(msg.y2)), identifier: 1, pressure, expiration: 'NEVER_EXPIRE' });
        else if (fingers > 1) touches.push({ x: 0, y: 0, identifier: 1, pressure: 0, expiration: 'NEVER_EXPIRE' });
        fingers = phase === 'up' ? 0 : touches.filter(t => t.pressure > 0).length;
        call('sendTouch', { touches, display: 0 });
    };

    const key = (usage: number, eventType: 'keydown' | 'keyup' | 'keypress') => call('sendKey', { codeType: 'Usb', eventType, keyCode: USB_PAGE | usage });

    const keyWithMods = (usage: number, phase: 'down' | 'up' | 'move' | 'press', mods: number[]) => {
        if (phase === 'up') {
            key(usage, 'keyup');
            for (const m of mods) key(m, 'keyup');
            return;
        }
        for (const m of mods) key(m, 'keydown');
        if (phase === 'down') return key(usage, 'keydown');
        key(usage, 'keypress');
        for (const m of [...mods].reverse()) key(m, 'keyup');
    };

    /** Without a hardware keyboard: a key and its modifiers through the shell, on the press only. */
    const shellKey = (usage: number, phase: 'down' | 'up' | 'move' | 'press', mods: number[]) => {
        if (phase === 'up' || phase === 'move') return;
        const code = androidKeycode(usage);
        if (code === null) return;
        const modCodes = mods.map(androidKeycode).filter((c): c is number => c !== null);
        // keycombination is Android 13's; before it a modifier is dropped.
        if (modCodes.length && (avd?.api ?? 0) >= 33) shell?.run(`input keycombination ${[...modCodes, code].join(' ')}`);
        else shell?.run(`input keyevent ${code}`);
    };

    // Text goes in as a paste, as on iOS, so the emulator's input method can't rewrite it.
    const pasteText = async (text: string) => {
        if (!ctl) return;
        await ctl.call('setClipboard', { text });
        shell?.run(`input keyevent ${KEYCODE_PASTE}`);
    };

    const rotate = (dir: 'left' | 'right') => {
        const turn = dir === 'left' ? TURN_LEFT : TURN_RIGHT;
        let next = turn[turningTo ?? rotation];
        // A phone's UI never turns upside down, so neither does the device here (as iPhone's doesn't).
        if (next === 'REVERSE_PORTRAIT' && !tablet) next = turn[next];
        turningTo = next === rotation ? null : next;
        call('setPhysicalModel', { target: 'ROTATION', value: { data: [0, 0, ROTATION_Z[next]] } });
        if (turningTo) void catchUpTurn(turningTo);
    };

    // The screenshot stream sends a frame only when the picture changes, and a
    // screen that doesn't turn (the home screen) doesn't change when the device
    // does: the turn would show only once something else on it moved. Ask for
    // the picture until it shows the turn (100–500 ms on an M-series Mac).
    let turnPoll = 0;
    const catchUpTurn = async (target: Rotation) => {
        const mine = ++turnPoll;
        const start = Date.now();
        await queue;
        while (!closed && ctl && mine === turnPoll && rotation !== target && Date.now() - start < 2_500) {
            await new Promise(r => setTimeout(r, 120));
            if (closed || !ctl || mine !== turnPoll || rotation === target) return;
            try {
                onImage(
                    await ctl.call<ScreenshotImage>('getScreenshot', { format: 'RGBA8888', width: JPEG_MAX_EDGE, height: JPEG_MAX_EDGE, display: 0 }, 2_000)
                );
            } catch {
                break;
            }
        }
        // Never got there (the emulator didn't turn): frames count again whatever they show.
        if (mine === turnPoll && turningTo === target) turningTo = null;
    };

    // ---- lifecycle ----

    const open = async () => {
        root = androidSdkRoot();
        if (!root) {
            ev.status('error', { error: 'No Android SDK with an emulator on this computer' });
            return;
        }
        avd = readAvd(avdName);
        if (!avd) {
            ev.status('error', { error: `No Android Virtual Device named ${avdName}` });
            return;
        }
        ev.name(avd.displayName);
        try {
            running = runningAvd(avdName) ?? null;
            if (!running || booting.has(avdName)) ev.status('booting');
            running = await bootAndroidEmulator(avdName);
            if (closed) return;
            ctl = await connect(root, running);
            shell = new DeviceShell(root, running);
            if (closed) {
                ctl.client.close();
                return;
            }
            const status = await ctl.call<EmulatorStatus>('getStatus', {});
            // The panel the emulator really has, which the AVD's config may not say.
            const hw: Record<string, string> = {
                ...Object.fromEntries((status?.hardwareConfig?.entry ?? []).map(e => [e.key, e.value])),
                ...(status?.platformConfig ?? {}),
            };
            const w = Number(hw['hw.lcd.width']);
            const h = Number(hw['hw.lcd.height']);
            if (w && h) avd = { ...avd, width: Math.min(w, h), height: Math.max(w, h), density: Number(hw['hw.lcd.density']) || avd.density };
            tablet = (avd.width / avd.density) * 160 >= 600;
            startStream();
        } catch (e) {
            if (!closed) ev.status('error', { error: grpcMessage(e) });
        }
    };

    return {
        open(q) {
            quality = q;
            void open();
        },
        setQuality(q) {
            quality = q;
        },
        requestFrame() {
            if (lastJpeg) ev.frame(lastJpeg.jpeg, lastJpeg.width, lastJpeg.height);
        },
        input(msg) {
            if (!ctl || !avd) return;
            switch (msg.type) {
                case 'touch':
                    touch(msg);
                    break;
                case 'button': {
                    const code = BUTTON_KEYCODES[String(msg.name || 'home')];
                    // A press goes in whole; the clients send no held buttons.
                    if (code !== undefined && phaseOf(msg.phase) !== 'up') shell?.run(`input keyevent ${code}`);
                    break;
                }
                case 'key': {
                    const usage = num(msg.usage);
                    if (usage <= 0 || usage > 0xffff) return;
                    if (avd.keyboard) keyWithMods(usage, phaseOf(msg.phase), modsOf(msg.mods));
                    else shellKey(usage, phaseOf(msg.phase), modsOf(msg.mods));
                    break;
                }
                case 'text':
                    if (typeof msg.text === 'string' && msg.text && msg.text.length <= TEXT_MAX_CHARS) void pasteText(msg.text).catch(fail);
                    break;
                case 'appearance':
                    if ((msg.value === 'light' || msg.value === 'dark') && root && running)
                        void adb(root, running, ['shell', 'cmd', 'uimode', 'night', msg.value === 'dark' ? 'yes' : 'no']).catch(fail);
                    break;
                case 'rotate':
                    if (msg.dir === 'left' || msg.dir === 'right') rotate(msg.dir);
                    break;
                default:
                    // shake, siri: nothing on Android
                    break;
            }
        },
        close() {
            closed = true;
            const s = stream;
            stream = null;
            s?.cancel();
            ctl?.client.close();
            ctl = null;
            shell?.close();
            shell = null;
        },
    };
}
