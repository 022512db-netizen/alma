// An iOS simulator on another Mac, watched and driven from here: that Mac's
// /ws/simulator/<udid> (electron/simulator-live.ts), the socket the iOS
// app's simulator view uses too. JPEG stills until the WebRTC video plays;
// input goes over the video's data channel while it is up, the socket
// otherwise. Positions are fractions (0…1) of the simulator's screen.

import { useEffect, useState, useSyncExternalStore } from 'react';
import useSWR from 'swr';
import type { HerdrBackend } from './backend';
import { herdrHosts } from './hosts';

export interface SimulatorDevice {
    udid: string;
    name: string;
    state: string;
    runtime: string;
    /** 'iPhone', 'iPad', 'Android' or 'other'. */
    family: string;
    platform?: 'ios' | 'android';
}

/** An Android emulator's id on the wire: `android:<avd name>`. */
export const isAndroidSimulator = (udid: string | null | undefined) => !!udid?.startsWith('android:');

export type SimulatorPhase = 'connecting' | 'booting' | 'waiting' | 'live' | 'gone' | 'error';

export interface SimulatorLiveState {
    phase: SimulatorPhase;
    name: string | null;
    /** The simulator's screen in points. */
    width: number;
    height: number;
    still: string | null;
    stream: MediaStream | null;
    video: boolean;
    error: string | null;
}

const INITIAL: SimulatorLiveState = { phase: 'connecting', name: null, width: 0, height: 0, still: null, stream: null, video: false, error: null };

const RTC_ATTEMPTS = 3;
const VIDEO_WATCHDOG_MS = 5_000;
/** A socket that closes this soon after the tunnel moved was closed by the move. */
const REDIAL_WINDOW_MS = 3_000;
const PHASES: SimulatorPhase[] = ['booting', 'waiting', 'live', 'gone', 'error'];

export type SimulatorInput =
    | { type: 'touch'; phase: 'down' | 'move' | 'up'; x: number; y: number; x2?: number; y2?: number }
    | { type: 'button'; name: 'home' | 'back' | 'lock' | 'side' | 'siri' | 'switcher' | 'volumeUp' | 'volumeDown' }
    | { type: 'key'; usage: number; mods?: number[] }
    | { type: 'text'; text: string }
    | { type: 'appearance'; value: 'light' | 'dark' }
    | { type: 'rotate'; dir: 'left' | 'right' }
    | { type: 'shake' };

/** The simulators the computer can run, booted ones first. */
export function useSimulators(backend: HerdrBackend | null) {
    return useSWR<SimulatorDevice[]>(
        backend ? ['herdr-simulators', backend.hostId] : null,
        async () => {
            const r = await backend!.get('/api/simulators');
            if (!r.ok || !Array.isArray(r.json?.devices)) throw new Error(r.json?.error?.message ?? r.json?.error ?? 'No simulators');
            return (r.json.devices as SimulatorDevice[]).sort((a, b) => Number(b.state === 'Booted') - Number(a.state === 'Booted'));
        },
        { revalidateOnFocus: false, dedupingInterval: 5000 }
    );
}

export class SimulatorLive {
    private state: SimulatorLiveState = INITIAL;
    private listeners = new Set<() => void>();
    private ws: WebSocket | null = null;
    private pc: RTCPeerConnection | null = null;
    private channel: RTCDataChannel | null = null;
    private attempts = 0;
    private reconnects = 0;
    private timers = new Set<ReturnType<typeof setTimeout>>();
    private retry: ReturnType<typeof setTimeout> | null = null;
    private kickedAt = 0;
    private unredial: () => void;
    private watchdog: ReturnType<typeof setTimeout> | null = null;
    private closed = false;

    constructor(
        private readonly backend: HerdrBackend,
        private readonly udid: string
    ) {
        this.unredial = herdrHosts.onRedial(backend.hostId, () => this.redial());
        this.connect();
    }

    /**
     * The tunnel came back or moved between the relay and the LAN: a socket
     * waiting out its backoff dials now, and one the switch is closing
     * redials without waiting.
     */
    private redial(): void {
        if (this.closed || this.state.phase === 'gone') return;
        this.kickedAt = Date.now();
        if (this.ws || !this.retry) return;
        clearTimeout(this.retry);
        this.retry = null;
        this.reconnects = 0;
        this.connect();
    }

    getState = (): SimulatorLiveState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    };

    private set(patch: Partial<SimulatorLiveState>): void {
        this.state = { ...this.state, ...patch };
        for (const fn of this.listeners) fn();
    }

    private later(ms: number, fn: () => void): void {
        const t = setTimeout(() => {
            this.timers.delete(t);
            if (!this.closed) fn();
        }, ms);
        this.timers.add(t);
    }

    private connect(): void {
        const ws = this.backend.socket(`/ws/simulator/${encodeURIComponent(this.udid)}`);
        this.ws = ws;
        ws.onopen = () => {
            this.reconnects = 0;
        };
        ws.onmessage = e => {
            if (this.ws !== ws || typeof e.data !== 'string') return;
            let msg: Record<string, unknown>;
            try {
                msg = JSON.parse(e.data);
            } catch {
                return;
            }
            void this.receive(msg);
        };
        ws.onclose = () => {
            if (this.ws !== ws || this.closed) return;
            this.ws = null;
            this.stopRTC(false);
            this.attempts = 0;
            // A simulator that was shut down stays shut down.
            if (this.state.phase === 'gone') return;
            this.set({ phase: this.state.phase === 'error' ? 'error' : 'connecting', video: false, stream: null });
            const delay = Date.now() - this.kickedAt < REDIAL_WINDOW_MS ? 0 : Math.min(8, 1.6 ** this.reconnects++) * 1000;
            this.retry = setTimeout(() => {
                this.retry = null;
                if (!this.closed) this.connect();
            }, delay);
        };
    }

    private send(msg: Record<string, unknown>): void {
        if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
    }

    private async receive(msg: Record<string, unknown>): Promise<void> {
        switch (msg.type) {
            case 'status': {
                const phase = PHASES.includes(msg.state as SimulatorPhase) ? (msg.state as SimulatorPhase) : this.state.phase;
                this.set({
                    phase,
                    name: typeof msg.name === 'string' ? msg.name : this.state.name,
                    error: typeof msg.error === 'string' ? msg.error : phase === 'live' ? null : this.state.error,
                });
                if (phase === 'live' && !this.pc && this.attempts < RTC_ATTEMPTS && typeof RTCPeerConnection !== 'undefined') {
                    this.attempts++;
                    this.send({ type: 'rtc_start' });
                }
                break;
            }
            case 'viewport':
                if (Number(msg.width) > 0 && Number(msg.height) > 0) this.set({ width: Number(msg.width), height: Number(msg.height) });
                break;
            case 'frame':
                if (typeof msg.data === 'string' && !this.state.video) {
                    this.set({ still: `data:image/jpeg;base64,${msg.data}`, phase: 'live' });
                }
                break;
            case 'error':
                if (typeof msg.message === 'string') this.set({ error: msg.message });
                break;
            case 'rtc_offer':
                if (typeof msg.sdp === 'string') await this.answer(msg.sdp, Array.isArray(msg.iceServers) ? (msg.iceServers as RTCIceServer[]) : []);
                break;
            case 'rtc_ice':
                if (msg.candidate && this.pc) await this.pc.addIceCandidate(msg.candidate as RTCIceCandidateInit).catch(() => {});
                break;
            case 'rtc':
                if (msg.state === 'failed' || msg.state === 'closed' || msg.state === 'unavailable') this.rtcLost(msg.state !== 'unavailable');
                break;
            default:
                break;
        }
    }

    private async answer(sdp: string, iceServers: RTCIceServer[]): Promise<void> {
        this.stopRTC(false);
        const pc = new RTCPeerConnection({ iceServers });
        this.pc = pc;
        pc.onicecandidate = e => {
            if (this.pc === pc && e.candidate) this.send({ type: 'rtc_ice', candidate: e.candidate.toJSON() });
        };
        pc.ontrack = e => {
            if (this.pc !== pc) return;
            this.set({ stream: e.streams[0] ?? new MediaStream([e.track]) });
        };
        pc.ondatachannel = e => {
            if (this.pc === pc) this.channel = e.channel;
        };
        pc.onconnectionstatechange = () => {
            if (this.pc !== pc) return;
            if (pc.connectionState === 'failed' || pc.connectionState === 'closed') this.rtcLost(true);
        };
        try {
            await pc.setRemoteDescription({ type: 'offer', sdp });
            const answer = await pc.createAnswer();
            await pc.setLocalDescription(answer);
            if (this.pc !== pc) return;
            this.send({ type: 'rtc_answer', sdp: pc.localDescription?.sdp ?? answer.sdp });
        } catch {
            this.rtcLost(true);
            return;
        }
        if (this.watchdog) clearTimeout(this.watchdog);
        this.watchdog = setTimeout(() => {
            this.watchdog = null;
            if (this.pc === pc && !this.state.video) this.rtcLost(false);
        }, VIDEO_WATCHDOG_MS);
    }

    /** The video element shows its first frame. */
    videoPlaying(): void {
        if (!this.pc || this.state.video) return;
        if (this.watchdog) clearTimeout(this.watchdog);
        this.watchdog = null;
        this.set({ video: true, still: null });
    }

    private rtcLost(retry: boolean): void {
        if (!this.pc) return;
        this.stopRTC(true);
        // The stills stopped while video played: ask for the current screen.
        this.send({ type: 'frame' });
        if (retry && this.attempts < RTC_ATTEMPTS) {
            this.later(6_000 * this.attempts, () => {
                if (this.pc || this.state.phase !== 'live') return;
                this.attempts++;
                this.send({ type: 'rtc_start' });
            });
        }
    }

    private stopRTC(tell: boolean): void {
        if (this.watchdog) clearTimeout(this.watchdog);
        this.watchdog = null;
        const pc = this.pc;
        this.pc = null;
        this.channel = null;
        if (!pc) return;
        pc.close();
        if (tell) this.send({ type: 'rtc_stop' });
        this.set({ stream: null, video: false });
    }

    input(msg: SimulatorInput): void {
        const data = JSON.stringify(msg);
        if (this.channel?.readyState === 'open') this.channel.send(data);
        else if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(data);
    }

    close(): void {
        this.closed = true;
        for (const t of this.timers) clearTimeout(t);
        this.timers.clear();
        if (this.retry) clearTimeout(this.retry);
        this.retry = null;
        this.unredial();
        this.stopRTC(true);
        const ws = this.ws;
        this.ws = null;
        ws?.close();
    }
}

/** One live simulator while the component is mounted. */
export function useSimulatorLive(backend: HerdrBackend | null, udid: string | null): { live: SimulatorLive | null; state: SimulatorLiveState } {
    const [state, setState] = useState<SimulatorLiveState>(INITIAL);
    const [live, setLive] = useState<SimulatorLive | null>(null);
    useEffect(() => {
        if (!backend || !udid) return;
        const s = new SimulatorLive(backend, udid);
        setLive(s);
        setState(s.getState());
        const off = s.subscribe(() => setState(s.getState()));
        return () => {
            off();
            s.close();
            setLive(null);
            setState(INITIAL);
        };
    }, [backend, udid]);
    return { live, state };
}

// ---- Keys and shape ----

const CODE_USAGES: Record<string, number> = {
    Enter: 40,
    NumpadEnter: 40,
    Escape: 41,
    Backspace: 42,
    Tab: 43,
    Space: 44,
    Minus: 45,
    Equal: 46,
    BracketLeft: 47,
    BracketRight: 48,
    Backslash: 49,
    Semicolon: 51,
    Quote: 52,
    Backquote: 53,
    Comma: 54,
    Period: 55,
    Slash: 56,
    Home: 74,
    PageUp: 75,
    Delete: 76,
    End: 77,
    PageDown: 78,
    ArrowRight: 79,
    ArrowLeft: 80,
    ArrowDown: 81,
    ArrowUp: 82,
};

/** The HID usage of a key press, or null for one the keyboard can't send. */
export function keyUsage(code: string): number | null {
    const letter = /^Key([A-Z])$/.exec(code);
    if (letter) return 4 + letter[1].charCodeAt(0) - 65;
    const digit = /^Digit([0-9])$/.exec(code);
    if (digit) return digit[1] === '0' ? 39 : 29 + Number(digit[1]);
    const fn = /^F([1-9]|1[0-2])$/.exec(code);
    if (fn) return 57 + Number(fn[1]);
    return CODE_USAGES[code] ?? null;
}

/** A phone's screen corners are about 13% of its width; an iPad's far less. */
export function screenRadius(w: number, h: number): number {
    if (!w || !h) return 0;
    const tall = Math.max(w, h) / Math.min(w, h) > 1.8;
    return Math.round(Math.min(w, h) * (tall ? 0.13 : 0.035));
}

// ---- The docked simulator: one per main window, next to the agent chat ----

export interface DockedSimulator {
    host: string;
    udid: string;
    name?: string;
}

const DOCK_KEY = 'alma.herdr.simulatorDock';
const WIDTH_KEY = 'alma.herdr.simulatorDockWidth';

function readDock(): DockedSimulator | null {
    try {
        const v = JSON.parse(localStorage.getItem(DOCK_KEY) ?? 'null');
        return v && typeof v.host === 'string' && typeof v.udid === 'string' ? v : null;
    } catch {
        return null;
    }
}

let dock: DockedSimulator | null = typeof localStorage === 'undefined' ? null : readDock();
const dockListeners = new Set<() => void>();

export const simulatorDock = {
    get: () => dock,
    subscribe: (fn: () => void) => {
        dockListeners.add(fn);
        return () => {
            dockListeners.delete(fn);
        };
    },
    set(next: DockedSimulator | null) {
        dock = next;
        try {
            if (next) localStorage.setItem(DOCK_KEY, JSON.stringify(next));
            else localStorage.removeItem(DOCK_KEY);
        } catch {
            // Remembering is a convenience.
        }
        for (const fn of dockListeners) fn();
    },
    width(): number {
        try {
            const w = Number(localStorage.getItem(WIDTH_KEY));
            return w >= 200 ? w : 340;
        } catch {
            return 340;
        }
    },
    setWidth(w: number) {
        try {
            localStorage.setItem(WIDTH_KEY, String(Math.round(w)));
        } catch {
            // As above.
        }
    },
};

export function useDockedSimulator(): DockedSimulator | null {
    return useSyncExternalStore(simulatorDock.subscribe, simulatorDock.get);
}
