import { describe, expect, it } from 'vitest';
import { doubaoSynthesize, doubaoTranscribe, doubaoTtsResource, forgetDoubaoStreamKeys, splitJsonObjects } from './doubao';
import type { DoubaoSocket } from './doubao-stream';
import { pcm16ToWav } from './wav';
import { parseWav } from './wav';
import { bodyJson, jsonReply, mockFetch } from './testutil';

const audio = Buffer.from('OggS-voice');
const ok = { 'X-Api-Status-Code': '20000000', 'X-Api-Message': 'OK' };

describe('doubao recognition (flash)', () => {
    it('posts base64 audio with App ID + Access Token headers', async () => {
        const f = mockFetch([jsonReply({ audio_info: { duration: 2499 }, result: { text: '关闭透传。', utterances: [] } }, 200, ok)]);
        const out = await doubaoTranscribe({ appId: '1234', apiKey: 'tok' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f);
        expect(out).toEqual({ text: '关闭透传。', language: null });
        const [c] = f.calls;
        expect(c.method).toBe('POST');
        expect(c.url).toBe('https://openspeech.bytedance.com/api/v3/auc/bigmodel/recognize/flash');
        expect(c.headers['x-api-app-key']).toBe('1234');
        expect(c.headers['x-api-access-key']).toBe('tok');
        expect(c.headers['x-api-key']).toBeUndefined();
        expect(c.headers['x-api-resource-id']).toBe('volc.bigasr.auc_turbo');
        expect(c.headers['x-api-request-id']).toMatch(/^[0-9a-f-]{36}$/);
        expect(c.headers['x-api-sequence']).toBe('-1');
        expect(bodyJson(c)).toEqual({ user: { uid: 'alma' }, audio: { data: audio.toString('base64') }, request: { model_name: 'bigmodel' } });
    });

    it('uses X-Api-Key without an App ID', async () => {
        const f = mockFetch([jsonReply({ result: { text: 'hi' } }, 200, ok)]);
        await doubaoTranscribe({ apiKey: 'new-key' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f);
        expect(f.calls[0].headers['x-api-key']).toBe('new-key');
        expect(f.calls[0].headers['x-api-app-key']).toBeUndefined();
        expect(f.calls[0].headers['x-api-access-key']).toBeUndefined();
    });

    it('reads silence as empty text and other status codes as errors', async () => {
        const silent = mockFetch([jsonReply({}, 200, { 'X-Api-Status-Code': '20000003', 'X-Api-Message': 'silence' })]);
        expect(await doubaoTranscribe({ apiKey: 'k' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, silent)).toEqual({ text: '', language: null });
        const bad = mockFetch([jsonReply({}, 403, { 'X-Api-Status-Code': '45000010', 'X-Api-Message': 'requested resource not granted' })]);
        // The streaming recognizer refuses the key as well.
        const refuse = async () => {
            const on: Record<string, (e: Error) => void> = {};
            setTimeout(() => on.error?.(new Error('Unexpected server response: 403')), 0);
            return { send() {}, close() {}, on: (ev: string, fn: (e: Error) => void) => void (on[ev] = fn) } as unknown as DoubaoSocket;
        };
        await expect(doubaoTranscribe({ apiKey: 'k' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, bad, { open: refuse })).rejects.toThrow(
            'Doubao: HTTP 403 45000010 requested resource not granted; streaming: HTTP 403 for volc.seedasr.sauc.duration'
        );
    });
});

describe('doubao recognition without the flash API', () => {
    /** A streaming socket that answers the last audio frame with `text`, counting opens. */
    function streaming(text: string) {
        const opened: string[] = [];
        const open = async (_url: string, headers: Record<string, string>): Promise<DoubaoSocket> => {
            opened.push(headers['X-Api-Resource-Id']);
            const on: Record<string, (arg?: unknown) => void> = {};
            setTimeout(() => on.open?.(), 0);
            return {
                send(data: Buffer) {
                    if ((data[1] & 0x0f) !== 0b0010) return;
                    const payload = Buffer.from(JSON.stringify({ result: { text } }));
                    const b = Buffer.alloc(12);
                    b.set([0x11, 0x93, 0x10, 0]);
                    b.writeInt32BE(-1, 4);
                    b.writeUInt32BE(payload.length, 8);
                    setTimeout(() => on.message?.(Buffer.concat([b, payload])), 0);
                },
                close() {},
                on(event: string, fn: (arg?: never) => void) {
                    on[event] = fn as (arg?: unknown) => void;
                },
            } as DoubaoSocket;
        };
        return { open, opened };
    }
    const wav = pcm16ToWav(Buffer.alloc(3200), 16000);

    it('a key the flash API refuses goes to the streaming recognizer, and straight there next time', async () => {
        forgetDoubaoStreamKeys();
        const s = streaming('打开设置。');
        const f = mockFetch([jsonReply({}, 403, { 'X-Api-Status-Code': '45000030', 'X-Api-Message': 'requested resource not granted' })]);
        expect(await doubaoTranscribe({ apiKey: 'new' }, { audio: wav, mimeType: 'audio/wav', fileName: 'a.wav' }, f, { open: s.open })).toEqual({ text: '打开设置。', language: null });
        expect(await doubaoTranscribe({ apiKey: 'new' }, { audio: wav, mimeType: 'audio/wav', fileName: 'a.wav' }, f, { open: s.open })).toEqual({ text: '打开设置。', language: null });
        expect(f.calls).toHaveLength(1);
        expect(s.opened).toEqual(['volc.seedasr.sauc.duration', 'volc.seedasr.sauc.duration']);
        forgetDoubaoStreamKeys();
    });

    it('a flash failure other than a refusal is not retried over streaming', async () => {
        forgetDoubaoStreamKeys();
        const s = streaming('x');
        const f = mockFetch([jsonReply({}, 500, { 'X-Api-Status-Code': '55000000', 'X-Api-Message': 'internal' })]);
        await expect(doubaoTranscribe({ apiKey: 'k' }, { audio: wav, mimeType: 'audio/wav', fileName: 'a.wav' }, f, { open: s.open })).rejects.toThrow(/HTTP 500 55000000 internal/);
        expect(s.opened).toEqual([]);
    });
});

describe('doubao synthesis (V3 HTTP)', () => {
    const pcm1 = Buffer.from([1, 0, 2, 0]);
    const pcm2 = Buffer.from([3, 0]);
    const chunked = [
        { code: 0, message: '', data: pcm1.toString('base64') },
        { code: 0, message: '', data: pcm2.toString('base64') },
        { code: 0, message: '', data: null, sentence: { text: '你好' } },
        { code: 20000000, message: 'ok', data: null, usage: { text_words: 2 } },
    ]
        .map(o => JSON.stringify(o))
        .join('\n');

    it('posts req_params for 24 kHz PCM and wraps the chunks as one WAV', async () => {
        const f = mockFetch([new Response(chunked, { status: 200 })]);
        const out = await doubaoSynthesize({ appId: '1234', apiKey: 'tok' }, '你好', f);
        const [c] = f.calls;
        expect(c.url).toBe('https://openspeech.bytedance.com/api/v3/tts/unidirectional');
        expect(c.headers['x-api-app-id']).toBe('1234');
        expect(c.headers['x-api-access-key']).toBe('tok');
        expect(c.headers['x-api-resource-id']).toBe('seed-tts-2.0');
        expect(c.headers['content-type']).toBe('application/json');
        expect(bodyJson(c)).toEqual({
            user: { uid: 'alma' },
            req_params: { text: '你好', speaker: 'zh_female_vv_uranus_bigtts', audio_params: { format: 'pcm', sample_rate: 24000 } },
        });
        const w = parseWav(out);
        expect(w.sampleRate).toBe(24000);
        expect(w.channels).toBe(1);
        expect(w.bitsPerSample).toBe(16);
        expect(w.data.equals(Buffer.concat([pcm1, pcm2]))).toBe(true);
    });

    it('throws on an error code in the stream', async () => {
        const f = mockFetch([new Response(JSON.stringify({ code: 55000000, message: 'resource ID is mismatched with speaker related resource', data: null }))]);
        await expect(doubaoSynthesize({ apiKey: 'k', ttsVoice: 'zh_female_shuangkuaisisi_moon_bigtts' }, 'x', f)).rejects.toThrow(/55000000 resource ID is mismatched/);
        expect(f.calls[0].headers['x-api-resource-id']).toBe('seed-tts-1.0');
        expect(f.calls[0].headers['x-api-key']).toBe('k');
    });

    it('infers the resource from the voice unless set', () => {
        expect(doubaoTtsResource({ apiKey: 'k' })).toBe('seed-tts-2.0');
        expect(doubaoTtsResource({ apiKey: 'k', ttsVoice: 'zh_female_shuangkuaisisi_moon_bigtts' })).toBe('seed-tts-1.0');
        expect(doubaoTtsResource({ apiKey: 'k', ttsVoice: 'S_abc123' })).toBe('seed-icl-1.0');
        expect(doubaoTtsResource({ apiKey: 'k', ttsVoice: 'S_abc123', ttsResource: 'seed-icl-2.0' })).toBe('seed-icl-2.0');
    });

    it('splits back-to-back JSON objects, braces in strings included', () => {
        expect(splitJsonObjects('{"a":"}{"}{"b":{"c":1}}\n{"d":"\\""}')).toEqual([{ a: '}{' }, { b: { c: 1 } }, { d: '"' }]);
    });
});
