import { describe, expect, it, vi } from 'vitest';
import { E2ESession } from './session';
import type { AeadStream } from './crypto';

describe('E2E asynchronous frame ordering', () => {
    const encoder = new TextEncoder();
    const decoder = new TextDecoder();
    const delay = () => new Promise(resolve => setTimeout(resolve, 10));
    it('preserves HTTP headers, chunks and end order despite asynchronous encryption', async () => {
        const frames: string[] = [];
        const session = new E2ESession({
            role: 'initiator',
            code: 'A'.repeat(43),
            send: data => frames.push(decoder.decode(data as Uint8Array)),
            onReady: () => {},
            onFrame: () => {},
            onError: vi.fn(),
        });
        session['state'] = 'ready';
        session['sendStream'] = {
            seal: async (bytes: Uint8Array) => {
                if (decoder.decode(bytes).includes('hres')) await delay();
                return bytes;
            },
        } as unknown as AeadStream;
        await Promise.all(['hres', 'hchunk', 'hend'].map(t => session.sendFrame({ t })));
        expect(frames.map(frame => JSON.parse(frame).t)).toEqual(['hres', 'hchunk', 'hend']);
    });
    it('preserves HTTP headers, chunks and end order despite asynchronous decryption', async () => {
        const frames: string[] = [];
        const session = new E2ESession({
            role: 'initiator',
            code: 'A'.repeat(43),
            send: () => {},
            onReady: () => {},
            onFrame: frame => frames.push(String(frame.t)),
            onError: vi.fn(),
        });
        session['state'] = 'ready';
        session['recvStream'] = {
            open: async (bytes: Uint8Array) => {
                if (decoder.decode(bytes).includes('hres')) await delay();
                return bytes;
            },
        } as unknown as AeadStream;
        await Promise.all(['hres', 'hchunk', 'hend'].map(t => session.onMessage(encoder.encode(JSON.stringify({ t })))));
        expect(frames).toEqual(['hres', 'hchunk', 'hend']);
    });
});
