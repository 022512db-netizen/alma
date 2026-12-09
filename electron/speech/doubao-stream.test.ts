import { gzipSync } from 'zlib';
import { describe, expect, it } from 'vitest';
import { doubaoFrame, doubaoStreamAudio, doubaoStreamTranscribe, parseDoubaoReply, type DoubaoSocket } from './doubao-stream';
import { pcm16ToWav } from './wav';

/** A server frame: a result (sequence and payload) or an error. */
function serverResult(json: unknown, last: boolean, gzip = false): Buffer {
    let payload: Buffer = Buffer.from(JSON.stringify(json));
    if (gzip) payload = gzipSync(payload);
    const head = Buffer.from([0x11, (0b1001 << 4) | (last ? 0b0011 : 0b0001), (1 << 4) | (gzip ? 1 : 0), 0]);
    const seq = Buffer.alloc(4);
    seq.writeInt32BE(last ? -2 : 1);
    const size = Buffer.alloc(4);
    size.writeUInt32BE(payload.length);
    return Buffer.concat([head, seq, size, payload]);
}

function serverError(code: number, message: string): Buffer {
    const msg = Buffer.from(message);
    const b = Buffer.alloc(12);
    b.set([0x11, 0b1111 << 4, 1 << 4, 0]);
    b.writeUInt32BE(code, 4);
    b.writeUInt32BE(msg.length, 8);
    return Buffer.concat([b, msg]);
}

interface Fake {
    url: string;
    headers: Record<string, string>;
    sent: Buffer[];
}

/** A socket that opens, records frames, and answers the last audio frame with `reply`; or refuses the handshake. */
function fakeServer(reply: (sent: Buffer[]) => Buffer[], refuse: (resource: string) => boolean = () => false) {
    const opened: Fake[] = [];
    const open = async (url: string, headers: Record<string, string>): Promise<DoubaoSocket> => {
        const fake: Fake = { url, headers, sent: [] };
        opened.push(fake);
        const on: Record<string, (arg?: unknown) => void> = {};
        setTimeout(() => {
            if (refuse(headers['X-Api-Resource-Id'])) on.error?.(new Error('Unexpected server response: 403'));
            else on.open?.();
        }, 0);
        return {
            send(data: Buffer) {
                fake.sent.push(data);
                if ((data[1] & 0x0f) === 0b0010) setTimeout(() => reply(fake.sent).forEach(m => on.message?.(m)), 0);
            },
            close() {},
            on(event: string, fn: (arg?: never) => void) {
                on[event] = fn as (arg?: unknown) => void;
            },
        } as DoubaoSocket;
    };
    return { open, opened };
}

const wav = (samples: number, rate = 16000, channels = 1) => pcm16ToWav(Buffer.alloc(samples * 2 * channels, 1), rate, channels);

describe('doubao streaming recognition', () => {
    it('sends the setup then 200 ms packets, the last one flagged, and reads the settled text', async () => {
        const s = fakeServer(() => [serverResult({ result: { text: '你好' } }, false), serverResult({ result: { text: '你好，世界。' } }, true)]);
        const out = await doubaoStreamTranscribe({ appId: '1234', apiKey: 'tok' }, { audio: wav(8000), mimeType: 'audio/wav', fileName: 'a.wav' }, { open: s.open });
        expect(out).toEqual({ text: '你好，世界。', resource: 'volc.seedasr.sauc.duration' });
        const [c] = s.opened;
        expect(c.url).toBe('wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_nostream');
        expect(c.headers['X-Api-App-Key']).toBe('1234');
        expect(c.headers['X-Api-Access-Key']).toBe('tok');
        expect(c.headers['X-Api-Key']).toBeUndefined();
        const [setup, ...audio] = c.sent;
        expect(setup.subarray(0, 4)).toEqual(Buffer.from([0x11, 0x10, 0x10, 0x00]));
        const json = JSON.parse(setup.subarray(8).toString());
        expect(json.audio).toEqual({ format: 'pcm', codec: 'raw', rate: 16000, bits: 16, channel: 1 });
        expect(json.request.model_name).toBe('bigmodel');
        // 0.5 s of 16 kHz = 16000 bytes: 6400 + 6400 + 3200.
        expect(audio.map(f => f.readUInt32BE(4))).toEqual([6400, 6400, 3200]);
        expect(audio.map(f => f[1])).toEqual([0x20, 0x20, 0x22]);
    });

    it('tries the next resource when one is refused, with X-Api-Key alone for a new-console key', async () => {
        const s = fakeServer(() => [serverResult({ result: { text: 'ok' } }, true, true)], r => r.startsWith('volc.seedasr'));
        const out = await doubaoStreamTranscribe({ apiKey: 'new' }, { audio: wav(100), mimeType: 'audio/wav', fileName: 'a.wav' }, { open: s.open });
        expect(out).toEqual({ text: 'ok', resource: 'volc.bigasr.sauc.duration' });
        expect(s.opened.map(o => o.headers['X-Api-Resource-Id'])).toEqual(['volc.seedasr.sauc.duration', 'volc.bigasr.sauc.duration']);
        expect(s.opened[0].headers['X-Api-Key']).toBe('new');
        expect(s.opened[0].headers['X-Api-App-Key']).toBeUndefined();
    });

    it('reads empty audio as silence and other errors as failures', async () => {
        const silent = fakeServer(() => [serverError(45000002, 'empty audio')]);
        expect((await doubaoStreamTranscribe({ apiKey: 'k' }, { audio: wav(10), mimeType: 'audio/wav', fileName: 'a.wav' }, { open: silent.open })).text).toBe('');
        const bad = fakeServer(() => [serverError(45000151, 'invalid audio format')]);
        await expect(doubaoStreamTranscribe({ apiKey: 'k' }, { audio: wav(10), mimeType: 'audio/wav', fileName: 'a.wav' }, { open: bad.open })).rejects.toThrow('Doubao: 45000151 invalid audio format');
    });

    it('turns any 16-bit WAV into 16 kHz mono, and passes Ogg/Opus and MP3 through', () => {
        const a = doubaoStreamAudio({ audio: wav(48000, 48000, 2), mimeType: 'audio/wav', fileName: 'a.wav' });
        expect(a.format).toBe('pcm');
        expect(a.packets.reduce((n, p) => n + p.length, 0)).toBe(32000);
        const ogg = doubaoStreamAudio({ audio: Buffer.from('OggS-voice'), mimeType: 'audio/ogg', fileName: 'v.ogg' });
        expect([ogg.format, ogg.codec, ogg.packets.length]).toEqual(['ogg', 'opus', 1]);
        expect(doubaoStreamAudio({ audio: Buffer.from('ID3'), mimeType: 'audio/mpeg', fileName: 'v.mp3' }).format).toBe('mp3');
        expect(() => doubaoStreamAudio({ audio: Buffer.from('x'), mimeType: 'audio/webm', fileName: 'v.webm' })).toThrow(/WAV, Ogg\/Opus or MP3/);
    });

    it('frames and parses', () => {
        const f = doubaoFrame(0b0010, 0b0010, 0, Buffer.from([1, 2]));
        expect([...f]).toEqual([0x11, 0x22, 0x00, 0x00, 0, 0, 0, 2, 1, 2]);
        expect(parseDoubaoReply(serverResult({ result: { text: 'x' } }, true))).toEqual({ kind: 'result', text: 'x', last: true });
        expect(parseDoubaoReply(serverError(55000031, 'busy'))).toEqual({ kind: 'error', code: 55000031, message: 'busy' });
        expect(parseDoubaoReply(Buffer.from([1]))).toBeNull();
    });
});
