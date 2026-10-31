// A computer's whole screen, watched and driven from here: the host's
// /ws/screen, the same socket the iOS app's "Control the Mac" uses. The host
// offers WebRTC video and this side answers; until the video plays (or when
// it never does) the socket's JPEG stills stand in. Input goes over the
// video's data channel while it is up, over the socket otherwise. A port of
// the iOS client's ScreenLiveModel.

import { useEffect, useState } from 'react';
import { writeTextToClipboard } from '@/lib/clipboard';
import type { HerdrBackend } from './backend';

export type ScreenPhase = 'connecting' | 'live' | 'unbound' | 'error';

export interface ScreenLiveState {
    phase: ScreenPhase;
    /** The display, in points; input is sent as fractions of it. */
    width: number;
    height: number;
    /** The latest still, as a data URL; null once video plays. */
    still: string | null;
    stream: MediaStream | null;
    /** Video is on screen, not stills. */
    video: boolean;
    error: string | null;
}

const INITIAL: ScreenLiveState = { phase: 'connecting', width: 0, height: 0, still: null, stream: null, video: false, error: null };

const RTC_ATTEMPTS = 3;
const VIDEO_WATCHDOG_MS = 5_000;

export type ScreenInput =
    | { type: 'pointer'; action: 'move' | 'down' | 'up' | 'click' | 'double' | 'right' | 'middle'; x: number; y: number }
    | { type: 'scroll'; x: number; y: number; dx: number; dy: number }
    | { type: 'text'; text: string }
    | { type: 'key'; key: string }
    | { type: 'clipboard'; text: string; paste: boolean };

export class ScreenLive {
    private state: ScreenLiveState = INITIAL;
    private listeners = new Set<() => void>();
    private ws: WebSocket | null = null;
    private pc: RTCPeerConnection | null = null;
    private channel: RTCDataChannel | null = null;
    private attempts = 0;
    private reconnects = 0;
    private timers = new Set<ReturnType<typeof setTimeout>>();
    private watchdog: ReturnType<typeof setTimeout> | null = null;
    private closed = false;

    constructor(private readonly backend: HerdrBackend) {
        this.connect();
    }

    getState = (): ScreenLiveState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    };

    private set(patch: Partial<ScreenLiveState>): void {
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
        const ws = this.backend.socket('/ws/screen');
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
            this.set({ phase: this.state.phase === 'error' ? 'error' : 'connecting', video: false, stream: null });
            this.later(Math.min(8, 1.6 ** this.reconnects++) * 1000, () => this.connect());
        };
    }

    private send(msg: Record<string, unknown>): void {
        if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
    }

    private async receive(msg: Record<string, unknown>): Promise<void> {
        switch (msg.type) {
            case 'status': {
                const bound = msg.bound === true;
                this.set({
                    phase: bound ? 'live' : 'unbound',
                    width: Number(msg.width) || this.state.width,
                    height: Number(msg.height) || this.state.height,
                    error: typeof msg.error === 'string' ? msg.error : null,
                });
                if (bound && !this.pc && this.attempts < RTC_ATTEMPTS && typeof RTCPeerConnection !== 'undefined') {
                    this.attempts++;
                    this.send({ type: 'rtc_start' });
                }
                break;
            }
            case 'frame':
                if (typeof msg.data === 'string' && !this.state.video) this.set({ still: `data:image/jpeg;base64,${msg.data}` });
                break;
            case 'error':
                if (typeof msg.message === 'string') this.set({ error: msg.message });
                break;
            case 'clipboard':
                // What was copied there can be pasted here. Through Electron's
                // clipboard: the web one is refused by the app's permission handler.
                if (typeof msg.text === 'string') void writeTextToClipboard(msg.text);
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
            const stream = e.streams[0] ?? new MediaStream([e.track]);
            this.set({ stream });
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
        // Video that never arrives is no better than none: keep the stills.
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

    input(msg: ScreenInput): void {
        const data = JSON.stringify(msg);
        if (this.channel?.readyState === 'open') this.channel.send(data);
        else if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(data);
    }

    close(): void {
        this.closed = true;
        for (const t of this.timers) clearTimeout(t);
        this.timers.clear();
        this.stopRTC(true);
        const ws = this.ws;
        this.ws = null;
        ws?.close();
    }
}

/** One live screen while the component is mounted. */
export function useScreenLive(backend: HerdrBackend | null): { live: ScreenLive | null; state: ScreenLiveState } {
    const [state, setState] = useState<ScreenLiveState>(INITIAL);
    const [live, setLive] = useState<ScreenLive | null>(null);
    useEffect(() => {
        if (!backend) return;
        const s = new ScreenLive(backend);
        setLive(s);
        setState(s.getState());
        const off = s.subscribe(() => setState(s.getState()));
        return () => {
            off();
            s.close();
            setLive(null);
            setState(INITIAL);
        };
    }, [backend]);
    return { live, state };
}
