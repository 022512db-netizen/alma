import { describe, expect, it, vi } from 'vitest';
import { E2ESession, PAIRING_REPLACED_ERROR } from './session';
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

describe('replaced pairing code', () => {
    const code = 'B'.repeat(43);
    // An initiator and a responder wired straight to each other.
    function pair(responder: { code: string; retired?: boolean }, tamper?: (msg: string) => string) {
        const errors: string[] = [];
        let toResponder: (data: Uint8Array | string) => void = () => {};
        const initiator = new E2ESession({
            role: 'initiator',
            code,
            send: data => toResponder(data),
            onReady: () => errors.push('ready'),
            onFrame: () => {},
            onError: message => errors.push(message),
        });
        const peer = new E2ESession({
            role: 'responder',
            code: responder.code,
            retired: responder.retired,
            send: data => void initiator.onMessage(typeof data === 'string' && tamper ? tamper(data) : data),
            onReady: () => {},
            onFrame: () => {},
            onError: () => {},
        });
        toResponder = data => void peer.onMessage(data);
        return { initiator, errors };
    }
    const settle = () => new Promise(resolve => setTimeout(resolve, 50));

    it('tells the phone to pair again, with proof', async () => {
        const { initiator, errors } = pair({ code, retired: true });
        await initiator.start();
        await settle();
        expect(errors).toEqual([PAIRING_REPLACED_ERROR]);
    });

    it('ignores a "replaced" whose proof does not check out', async () => {
        const { initiator, errors } = pair({ code, retired: true }, msg => {
            const obj = JSON.parse(msg);
            return JSON.stringify({ ...obj, proof: 'A'.repeat(43) });
        });
        await initiator.start();
        await settle();
        expect(errors).toEqual(['Peer rejected handshake: pairing-replaced']);
    });

    it('still pairs with the live code', async () => {
        const { initiator, errors } = pair({ code });
        await initiator.start();
        await settle();
        expect(errors).toEqual(['ready']);
    });
});
