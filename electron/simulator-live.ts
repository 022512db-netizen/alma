/**
 * Live view + remote control of an iOS Simulator on this Mac: `/ws/simulator/<udid>`.
 *
 * The phone (or another Mac's Alma) shows the simulator's screen edge to edge
 * and drives it with its own finger and keyboard, so iOS work can go on away
 * from the desk. Nothing appears on this Mac's display: SimTool (simtool/)
 * reads the simulator's framebuffer straight from CoreSimulator and posts
 * Indigo HID touches, keys and buttons, which works with Simulator.app closed
 * and the display asleep.
 *
 * Picture: SimTool sends a JPEG each time the screen changes (up to 60 fps).
 * They go out on this socket, or — once the WebRTC upgrade connects — are
 * painted into an H.264 track by the bridge window, which is what makes the
 * relay usable.
 *
 * Wire (JSON text frames), the same shapes as /ws/screen where they overlap:
 *   mac -> client : {type:'status', state:'booting'|'waiting'|'live'|'gone'|'error', udid, name?, error?}
 *                   {type:'viewport', width, height, pixelWidth, pixelHeight}
 *                   {type:'frame', data, width, height, seq}
 *                   {type:'error', message}
 *                   {type:'rtc_offer', sdp, iceServers} | {type:'rtc_ice', candidate} | {type:'rtc', state} | {type:'rtc_stats', ...}
 *   client -> mac : {type:'touch', phase:'down'|'move'|'up', x, y, x2?, y2?} // 0…1 of the screen; x2/y2 a second finger
 *                   {type:'button', name:'home'|'lock'|'side'|'siri'|'switcher'|'volumeUp'|'volumeDown', phase?:'down'|'up'|'press'}
 *                   {type:'key', usage, phase?, mods?}                 // HID keyboard page usages
 *                   {type:'text', text}                                // pasted, so any IME is bypassed
 *                   {type:'appearance', value:'light'|'dark'}
 *                   {type:'rotate', dir:'left'|'right'}                // a quarter turn, as Simulator.app's ⌘← / ⌘→
 *                   {type:'shake'}
 *                   {type:'frame'}                                     // resend the current screen
 *                   {type:'rtc_start', relayOnly?} | {type:'rtc_answer', sdp} | {type:'rtc_ice', candidate} | {type:'rtc_stop'}
 */

import { app } from 'electron';
import { execFile, spawn, type ChildProcess } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { WebSocket } from 'ws';
import { iabRtcBridge, type RtcIceServer, type RtcSession } from './iab-rtc-bridge';
import type { IabFrame } from './tools/iabManager';

export interface SimulatorLiveOptions {
    iceServers?: () => Promise<RtcIceServer[]>;
}

export interface SimulatorDevice {
    udid: string;
    name: string;
    state: string;
    runtime: string;
    family: 'iPhone' | 'iPad' | 'other';
}

const FALLBACK_ICE_SERVERS: RtcIceServer[] = [{ urls: 'stun:stun.cloudflare.com:3478' }];
// A phone's screen is ~1300 px tall at most once the simulator fills it;
// the iPad's longer edge gets the same budget.
const JPEG_MAX_EDGE = 1400;
const JPEG_QUALITY = 0.7;
const MAX_FPS = 60;
// Painted into H.264 by the bridge, so the JPEG can be close to lossless.
const JPEG_RTC_QUALITY = 0.85;
const MAX_BUFFERED_BYTES = 1_500_000;
const VIDEO_MAX_BITRATE = 8_000_000;
const VIDEO_START_BITRATE = 3_000_000;
const VIDEO_MIN_BITRATE = 500_000;
const BOOT_TIMEOUT_MS = 120_000;
const TEXT_MAX_CHARS = 64 * 1024;
// HID keyboard usages for ⌘V.
const USAGE_V = 25;
const USAGE_LEFT_GUI = 227;

// ---- orientation ----

// UIDeviceOrientation, per simulator rather than per socket: the phone and the
// desktop watching the same simulator see it turned the same way.
// 1 portrait, 2 upside down, 3 landscape left, 4 landscape right.
const orientations = new Map<string, number>();
const orientationListeners = new Map<string, Set<(value: number) => void>>();
const TURN_LEFT: Record<number, number> = { 1: 3, 3: 2, 2: 4, 4: 1 };
const TURN_RIGHT: Record<number, number> = { 1: 4, 4: 2, 2: 3, 3: 1 };

/** A quarter turn. iPhone apps never take upside down, so a phone turns on past it, as a real one does. */
export function nextOrientation(current: number, dir: 'left' | 'right', family: SimulatorDevice['family']): number {
    const turn = dir === 'left' ? TURN_LEFT : TURN_RIGHT;
    const next = turn[current] ?? 1;
    return next === 2 && family === 'iPhone' ? turn[next] : next;
}

function setOrientation(udid: string, value: number): void {
    orientations.set(udid, value);
    for (const listener of orientationListeners.get(udid) ?? []) listener(value);
}

// ---- simctl ----

const XCODE_DEVELOPER_DIR = '/Applications/Xcode.app/Contents/Developer';

/** DEVELOPER_DIR for simctl: the Command Line Tools have no simulators, so an inherited one that points there is replaced. */
function simctlEnv(): NodeJS.ProcessEnv {
    const env = { ...process.env };
    const dir = env.DEVELOPER_DIR;
    if (!dir || !existsSync(path.join(dir, 'Platforms', 'iPhoneSimulator.platform'))) {
        if (existsSync(XCODE_DEVELOPER_DIR)) env.DEVELOPER_DIR = XCODE_DEVELOPER_DIR;
        else delete env.DEVELOPER_DIR;
    }
    return env;
}

function simctl(args: string[], input?: string, timeout = 30_000): Promise<string> {
    return new Promise((resolve, reject) => {
        const child = execFile('xcrun', ['simctl', ...args], { env: simctlEnv(), timeout, maxBuffer: 16 * 1024 * 1024 }, (err, stdout, stderr) => {
            if (err) reject(new Error(String(stderr || err.message).trim()));
            else resolve(stdout);
        });
        if (input !== undefined) child.stdin?.end(input);
    });
}

function familyOf(name: string, typeId: string): SimulatorDevice['family'] {
    if (/iPad/i.test(name) || /iPad/i.test(typeId)) return 'iPad';
    if (/iPhone/i.test(name) || /iPhone/i.test(typeId)) return 'iPhone';
    return 'other';
}

/** The iOS simulators this Mac can run, booted ones first, newest runtime first. */
export async function listSimulators(): Promise<SimulatorDevice[]> {
    if (process.platform !== 'darwin') return [];
    const json = JSON.parse(await simctl(['list', '-j', 'devices', 'available'])) as {
        devices: Record<string, Array<{ udid: string; name: string; state: string; deviceTypeIdentifier?: string }>>;
    };
    const out: SimulatorDevice[] = [];
    for (const [runtimeId, devices] of Object.entries(json.devices)) {
        const m = /SimRuntime\.iOS-(\d+)-(\d+)/.exec(runtimeId);
        if (!m) continue; // watchOS, tvOS, visionOS: not this feature
        for (const d of devices) {
            out.push({ udid: d.udid, name: d.name, state: d.state, runtime: `iOS ${m[1]}.${m[2]}`, family: familyOf(d.name, d.deviceTypeIdentifier ?? '') });
        }
    }
    const version = (r: string) =>
        r
            .replace('iOS ', '')
            .split('.')
            .reduce((a, b) => a * 100 + Number(b), 0);
    return out.sort(
        (a, b) => Number(b.state === 'Booted') - Number(a.state === 'Booted') || version(b.runtime) - version(a.runtime) || a.name.localeCompare(b.name)
    );
}

async function deviceState(udid: string): Promise<SimulatorDevice | undefined> {
    return (await listSimulators()).find(d => d.udid === udid);
}

/** Boots headless (no Simulator.app window) and waits until it is up. */
export async function bootSimulator(udid: string): Promise<void> {
    try {
        await simctl(['boot', udid]);
    } catch (e) {
        // Already booted (or booting) is fine.
        if (!/current state: Booted|Unable to boot device in current state: Booting/i.test(e instanceof Error ? e.message : String(e))) throw e;
    }
    await simctl(['bootstatus', udid, '-b'], undefined, BOOT_TIMEOUT_MS);
}

export async function shutdownSimulator(udid: string): Promise<void> {
    try {
        await simctl(['shutdown', udid]);
    } catch (e) {
        if (!/current state: Shutdown/i.test(e instanceof Error ? e.message : String(e))) throw e;
    }
}

// ---- SimTool ----

// Dev: ./simtool/SimTool.app — built by `pnpm build:simtool`.
// Packaged: Resources/SimTool.app — bundled by electron-builder.
function resolveSimTool(): string | null {
    const rel = ['SimTool.app', 'Contents', 'MacOS', 'SimTool'];
    const candidates: string[] = [];
    if (process.resourcesPath) candidates.push(path.join(process.resourcesPath, ...rel));
    try {
        const selfDir = path.dirname(fileURLToPath(import.meta.url));
        candidates.push(path.join(selfDir, '..', '..', 'simtool', ...rel), path.join(selfDir, '..', '..', '..', 'simtool', ...rel));
    } catch {
        // fileURLToPath can throw in some bundling scenarios; ignore.
    }
    try {
        const appRoot = app.getAppPath();
        candidates.push(path.join(appRoot, 'simtool', ...rel), path.join(appRoot, '..', 'simtool', ...rel));
    } catch {
        /* app not ready yet */
    }
    return candidates.find(p => existsSync(p)) ?? null;
}

/** SimTool's stdout: u32 length, u8 kind, then a frame (u16 w, u16 h, JPEG) or a JSON event. */
function readRecords(child: ChildProcess, onFrame: (jpeg: Buffer, width: number, height: number) => void, onEvent: (event: Record<string, unknown>) => void) {
    let buf: Buffer = Buffer.alloc(0);
    child.stdout?.on('data', (chunk: Buffer) => {
        buf = buf.length ? Buffer.concat([buf, chunk]) : chunk;
        while (buf.length >= 4) {
            const len = buf.readUInt32BE(0);
            if (buf.length < 4 + len) break;
            const kind = buf[4];
            const body = buf.subarray(5, 4 + len);
            buf = buf.subarray(4 + len);
            if (kind === 1 && body.length > 4) {
                onFrame(body.subarray(4), body.readUInt16BE(0), body.readUInt16BE(2));
            } else if (kind === 2) {
                try {
                    onEvent(JSON.parse(body.toString('utf8')));
                } catch {
                    // malformed event: ignore
                }
            }
        }
    });
}

// ---- socket ----

export function attachSimulatorLiveSocket(ws: WebSocket, udid: string, options: SimulatorLiveOptions = {}): void {
    let closed = false;
    let seq = 0;
    let tool: ChildProcess | null = null;
    let name = '';
    let latestFrame: IabFrame | null = null;
    let pendingFlush: NodeJS.Timeout | null = null;
    let rtc: RtcSession | null = null;
    let rtcConnected = false;
    let rtcGeneration = 0;
    let lastError = '';
    let family: SimulatorDevice['family'] = 'other';

    const send = (msg: Record<string, unknown>) => {
        if (closed || ws.readyState !== ws.OPEN) return;
        try {
            ws.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    };
    const status = (state: string, extra: Record<string, unknown> = {}) =>
        send({ type: 'status', state, udid, name, mode: rtcConnected ? 'video' : 'jpeg', ...extra });
    const sendError = (message: string) => {
        if (message === lastError) return;
        lastError = message;
        send({ type: 'error', message });
    };

    // The newest frame wins: a socket that is behind skips to it instead of queueing.
    const flush = () => {
        pendingFlush = null;
        if (closed || !latestFrame || rtcConnected) return;
        if (ws.bufferedAmount > MAX_BUFFERED_BYTES) {
            pendingFlush = setTimeout(flush, 30);
            return;
        }
        seq += 1;
        send({ type: 'frame', data: latestFrame.data, width: latestFrame.width, height: latestFrame.height, seq });
    };

    const onFrame = (jpeg: Buffer, width: number, height: number) => {
        latestFrame = { data: jpeg.toString('base64'), width, height };
        if (rtc) rtc.sendFrame(latestFrame);
        if (!pendingFlush) flush();
    };

    const command = (msg: Record<string, unknown>) => {
        if (!tool?.stdin || tool.stdin.destroyed) return;
        tool.stdin.write(`${JSON.stringify(msg)}\n`);
    };

    const startTool = (quality: number) => {
        const bin = resolveSimTool();
        if (!bin) {
            status('error', { error: 'The SimTool helper is not available' });
            return;
        }
        const child = spawn(bin, ['serve', udid, String(JPEG_MAX_EDGE), String(quality), String(MAX_FPS)], {
            env: simctlEnv(),
            stdio: ['pipe', 'pipe', 'pipe'],
        });
        tool = child;
        // A new SimTool starts portrait: tell it how the simulator is turned.
        const turned = orientations.get(udid) ?? 1;
        if (turned !== 1) command({ t: 'orientation', value: turned });
        child.stderr?.on('data', d => console.warn('[simulator-live] SimTool:', String(d).trim()));
        child.stdin?.on('error', () => undefined);
        readRecords(child, onFrame, event => {
            if (tool !== child) return;
            switch (event.type) {
                case 'ready':
                    name = typeof event.name === 'string' ? event.name : name;
                    status('live');
                    break;
                case 'waiting':
                    status('waiting');
                    break;
                case 'size':
                    send({ type: 'viewport', width: event.width, height: event.height, pixelWidth: event.pixelWidth, pixelHeight: event.pixelHeight });
                    break;
                case 'gone':
                    orientations.delete(udid);
                    status('gone');
                    break;
                case 'error':
                    sendError(String(event.message || 'SimTool failed'));
                    break;
                default:
                    break;
            }
        });
        child.on('exit', code => {
            if (tool !== child) return;
            tool = null;
            if (!closed && code) status('error', { error: lastError || `SimTool exited with ${code}` });
        });
    };

    const restartTool = (quality: number) => {
        const old = tool;
        tool = null;
        old?.kill();
        startTool(quality);
    };

    // ---- input ----
    const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
    const frac = (v: unknown) => Math.min(1, Math.max(0, num(v)));
    const phaseOf = (v: unknown) => (v === 'down' || v === 'up' || v === 'move' ? v : 'press');

    const pasteText = async (text: string) => {
        await simctl(['pbcopy', udid], text);
        command({ t: 'key', usage: USAGE_V, phase: 'press', mods: [USAGE_LEFT_GUI] });
    };

    const handleInput = (msg: Record<string, unknown>) => {
        switch (msg.type) {
            case 'touch':
                command({
                    t: 'touch',
                    phase: phaseOf(msg.phase),
                    x: frac(msg.x),
                    y: frac(msg.y),
                    ...(typeof msg.x2 === 'number' ? { x2: frac(msg.x2), y2: frac(msg.y2) } : {}),
                });
                break;
            case 'button': {
                const name = String(msg.name || 'home');
                if (name === 'switcher') {
                    // Two quick presses of Home open the app switcher, as on a phone with a button.
                    command({ t: 'button', name: 'home', phase: 'press' });
                    command({ t: 'button', name: 'home', phase: 'press' });
                } else if (['home', 'lock', 'side', 'siri', 'volumeUp', 'volumeDown'].includes(name)) {
                    command({ t: 'button', name, phase: phaseOf(msg.phase) });
                }
                break;
            }
            case 'key': {
                const usage = num(msg.usage);
                if (usage <= 0 || usage > 0xffff) return;
                const mods = Array.isArray(msg.mods) ? msg.mods.filter((m): m is number => typeof m === 'number' && m >= 224 && m <= 231) : [];
                command({ t: 'key', usage, phase: phaseOf(msg.phase), mods });
                break;
            }
            case 'text':
                if (typeof msg.text === 'string' && msg.text && msg.text.length <= TEXT_MAX_CHARS) {
                    void pasteText(msg.text).catch(e => sendError(e instanceof Error ? e.message : String(e)));
                }
                break;
            case 'appearance':
                if (msg.value === 'light' || msg.value === 'dark') {
                    void simctl(['ui', udid, 'appearance', msg.value]).catch(e => sendError(e instanceof Error ? e.message : String(e)));
                }
                break;
            case 'rotate':
                if (msg.dir === 'left' || msg.dir === 'right') setOrientation(udid, nextOrientation(orientations.get(udid) ?? 1, msg.dir, family));
                break;
            case 'shake':
                // What Simulator.app's Device ▸ Shake posts.
                void simctl(['notify_post', udid, 'com.apple.UIKit.SimulatorShake']).catch(e => sendError(e instanceof Error ? e.message : String(e)));
                break;
            case 'frame':
                if (latestFrame) {
                    seq += 1;
                    send({ type: 'frame', data: latestFrame.data, width: latestFrame.width, height: latestFrame.height, seq });
                } else command({ t: 'frame' });
                break;
            case 'rtc_start':
                void startRtc(msg.relayOnly === true);
                break;
            case 'rtc_answer':
                if (typeof msg.sdp === 'string') rtc?.answer(msg.sdp);
                break;
            case 'rtc_ice':
                if (msg.candidate && typeof msg.candidate === 'object') rtc?.addIce(msg.candidate);
                break;
            case 'rtc_stop':
                stopRtc('closed');
                break;
            default:
                break;
        }
    };

    // ---- WebRTC ----
    const stopRtc = (state: string) => {
        const wasConnected = rtcConnected;
        const session = rtc;
        rtc = null;
        rtcConnected = false;
        rtcGeneration += 1;
        try {
            session?.close();
        } catch {
            // already gone
        }
        if (session) send({ type: 'rtc', state });
        if (wasConnected && !closed) {
            restartTool(JPEG_QUALITY);
            status('live');
            flush();
        }
    };

    const startRtc = async (relayOnly: boolean) => {
        stopRtc('closed');
        if (!iabRtcBridge.available) {
            send({ type: 'rtc', state: 'unavailable' });
            return;
        }
        const generation = rtcGeneration;
        let iceServers: RtcIceServer[] = FALLBACK_ICE_SERVERS;
        try {
            const fetched = options.iceServers ? await options.iceServers() : [];
            if (fetched.length > 0) iceServers = fetched;
        } catch (e) {
            console.warn('[simulator-live] ICE servers unavailable, STUN only:', e instanceof Error ? e.message : e);
        }
        if (closed || generation !== rtcGeneration) return;
        if (relayOnly && !iceServers.some(s => (Array.isArray(s.urls) ? s.urls : [s.urls]).some(u => u.startsWith('turn')))) {
            send({ type: 'rtc', state: 'failed' });
            send({ type: 'error', message: 'No TURN server available for a relay-only connection' });
            return;
        }
        try {
            const session = await iabRtcBridge.createSession({
                iceServers,
                relayOnly,
                width: latestFrame?.width,
                height: latestFrame?.height,
                maxBitrate: VIDEO_MAX_BITRATE,
                startBitrate: VIDEO_START_BITRATE,
                minBitrate: VIDEO_MIN_BITRATE,
                handlers: {
                    onOffer: sdp => {
                        if (rtc === session) send({ type: 'rtc_offer', sdp, iceServers });
                    },
                    onIce: candidate => {
                        if (rtc === session) send({ type: 'rtc_ice', candidate });
                    },
                    onSource: () => undefined,
                    onStats: stats => {
                        if (rtc === session && rtcConnected) send({ type: 'rtc_stats', ...stats });
                    },
                    onState: state => {
                        if (rtc !== session) return;
                        console.log(`[simulator-live] rtc ${state}`);
                        if (state === 'connected') {
                            rtcConnected = true;
                            send({ type: 'rtc', state });
                            status('live');
                            // The picture now goes through H.264: richer JPEGs cost nothing on the wire.
                            restartTool(JPEG_RTC_QUALITY);
                            if (latestFrame) session.sendFrame(latestFrame);
                            return;
                        }
                        if (state === 'failed' || state === 'closed') {
                            stopRtc(state);
                            return;
                        }
                        rtcConnected = false;
                        send({ type: 'rtc', state });
                        if (state === 'disconnected') flush();
                    },
                    onInput: text => {
                        let msg: Record<string, unknown>;
                        try {
                            msg = JSON.parse(text);
                        } catch {
                            return;
                        }
                        if (msg && typeof msg === 'object' && !String(msg.type).startsWith('rtc_')) handleInput(msg);
                    },
                },
            });
            if (closed || generation !== rtcGeneration) {
                session.close();
                return;
            }
            rtc = session;
            if (latestFrame) session.sendFrame(latestFrame);
        } catch (e) {
            send({ type: 'rtc', state: 'failed' });
            send({ type: 'error', message: e instanceof Error ? e.message : String(e) });
        }
    };

    // ---- lifecycle ----
    const open = async () => {
        if (process.platform !== 'darwin') {
            status('error', { error: 'iOS simulators run only on macOS' });
            return;
        }
        let device: SimulatorDevice | undefined;
        try {
            device = await deviceState(udid);
        } catch (e) {
            status('error', { error: e instanceof Error ? e.message : String(e) });
            return;
        }
        if (!device) {
            status('error', { error: 'No simulator with that UDID' });
            return;
        }
        name = device.name;
        family = device.family;
        if (device.state !== 'Booted') {
            // A simulator boots upright.
            orientations.delete(udid);
            status('booting');
            try {
                await bootSimulator(udid);
            } catch (e) {
                status('error', { error: e instanceof Error ? e.message : String(e) });
                return;
            }
        }
        if (!closed) startTool(JPEG_QUALITY);
    };
    const onOrientation = (value: number) => command({ t: 'orientation', value });
    let listeners = orientationListeners.get(udid);
    if (!listeners) orientationListeners.set(udid, (listeners = new Set()));
    listeners.add(onOrientation);
    void open();

    ws.on('message', raw => {
        let msg: Record<string, unknown>;
        try {
            msg = JSON.parse(String(raw));
        } catch {
            return;
        }
        if (msg && typeof msg === 'object') handleInput(msg);
    });

    ws.on('close', () => {
        closed = true;
        listeners.delete(onOrientation);
        if (!listeners.size) orientationListeners.delete(udid);
        if (pendingFlush) clearTimeout(pendingFlush);
        stopRtc('closed');
        tool?.kill();
        tool = null;
    });
}
