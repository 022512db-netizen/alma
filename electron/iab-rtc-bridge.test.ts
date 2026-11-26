import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ BrowserWindow: class {} }));

import { EventEmitter } from 'node:events';
import type { WebSocket } from 'ws';
import { bridgeCanvasOptions, iabRtcBridge } from './iab-rtc-bridge';

/** The native app's /ws/iab-host socket, as attachNativeHost sees it. */
class FakeHostSocket extends EventEmitter {
    readonly OPEN = 1;
    readyState = 1;
    sent: Array<{ type: string; m: Record<string, unknown> }> = [];
    send(data: string): void {
        this.sent.push(JSON.parse(data));
    }
    /** host -> server */
    bridge(m: Record<string, unknown>): void {
        this.emit('message', Buffer.from(JSON.stringify({ type: 'rtc_bridge', m })));
    }
}

describe('native bridge (the desktop app over /ws/iab-host)', () => {
    it('takes sessions once ready, relays both ways, and fails them when the host goes', async () => {
        iabRtcBridge.configure(23001);
        const host = new FakeHostSocket();
        iabRtcBridge.attachNativeHost(host as unknown as WebSocket);
        // Other host traffic (live_*, responses) is not the bridge's.
        host.emit('message', Buffer.from(JSON.stringify({ type: 'response', id: 'x', status: 200 })));
        host.bridge({ t: 'ready', codecs: ['video/H264'] });
        expect(iabRtcBridge.videoCodecs).toEqual(['video/H264']);

        const seen: string[] = [];
        const session = await iabRtcBridge.createSession({
            iceServers: [],
            source: { kind: 'display', id: 'screen:1:0', maxWidth: 2560, maxHeight: 2560 },
            audio: true,
            maxBitrate: 12_000_000,
            startBitrate: 4_000_000,
            minBitrate: 1_000_000,
            handlers: {
                onOffer: sdp => seen.push(`offer ${sdp}`),
                onIce: c => seen.push(`ice ${JSON.stringify(c)}`),
                onState: st => seen.push(`state ${st}`),
                onInput: msg => seen.push(`input ${msg}`),
                onSource: (kind, w, h, audio) => seen.push(`source ${kind} ${w}x${h} ${audio}`),
                onStats: l => seen.push(`stats ${l.width}`),
            },
        } as Parameters<typeof iabRtcBridge.createSession>[0]);
        const create = host.sent[0];
        expect(create.type).toBe('rtc_bridge');
        expect(create.m).toMatchObject({
            t: 'create',
            id: session.id,
            source: { kind: 'display', id: 'screen:1:0' },
            audio: true,
            maxBitrate: 12_000_000,
        });

        const id = session.id;
        host.bridge({ t: 'source', id, kind: 'display', width: 2560, height: 1662, audio: true });
        host.bridge({ t: 'offer', id, sdp: 'v=0' });
        host.bridge({ t: 'ice', id, candidate: { candidate: 'c' } });
        host.bridge({ t: 'state', id, state: 'connected' });
        host.bridge({ t: 'input', id, msg: '{"type":"tap"}' });
        host.bridge({ t: 'stats', id, live: { width: 2560 } });
        host.bridge({ t: 'offer', id: 'someone-else', sdp: 'nope' });
        expect(seen).toEqual(['source display 2560x1662 true', 'offer v=0', 'ice {"candidate":"c"}', 'state connected', 'input {"type":"tap"}', 'stats 2560']);

        session.answer('v=0 answer');
        session.addIce({ candidate: 'p' });
        session.sendFrame({ data: 'AAAA', width: 1, height: 1 } as Parameters<typeof session.sendFrame>[0]);
        expect(host.sent.slice(1).map(s => s.m.t)).toEqual(['answer', 'ice', 'frame']);

        // A second session, then the host goes: it fails, the closed one stays quiet.
        session.close();
        expect(host.sent.at(-1)?.m).toEqual({ t: 'close', id });
        const states: string[] = [];
        await iabRtcBridge.createSession({
            iceServers: [],
            handlers: { onOffer() {}, onIce() {}, onInput() {}, onState: st => states.push(st) },
        } as Parameters<typeof iabRtcBridge.createSession>[0]);
        host.readyState = 3;
        host.emit('close');
        expect(states).toEqual(['failed']);
        expect(seen.filter(s => s.startsWith('state'))).toEqual(['state connected']);
        expect(iabRtcBridge.videoCodecs).toEqual([]);
    });
});

describe('bridgeCanvasOptions', () => {
    it('keeps the Linux bridge canvas off the GPU, where NVIDIA/Wayland feeds the encoder blank (green) frames', () => {
        expect(bridgeCanvasOptions('linux')).toEqual({ alpha: false, willReadFrequently: true });
    });

    it('keeps the low-latency accelerated canvas elsewhere', () => {
        expect(bridgeCanvasOptions('darwin')).toEqual({ alpha: false, desynchronized: true });
        expect(bridgeCanvasOptions('win32')).toEqual({ alpha: false, desynchronized: true });
    });
});
