import { describe, expect, it } from 'vitest';
import { deepgramSynthesize, deepgramTranscribe } from './deepgram';
import { parseWav } from './wav';
import { bodyJson, jsonReply, mockFetch, wavFixture } from './testutil';

const audio = Buffer.from('OggS-voice');

describe('deepgram', () => {
    it('transcribes raw audio with /v1/listen, detecting the language', async () => {
        const f = mockFetch([
            jsonReply({ results: { channels: [{ detected_language: 'zh-CN', alternatives: [{ transcript: ' 你好 世界 ' }] }] } }),
        ]);
        const out = await deepgramTranscribe({ apiKey: 'dg-key' }, { audio, mimeType: 'audio/ogg', fileName: 'voice.ogg' }, f);
        expect(out).toEqual({ text: '你好 世界', language: 'zh' });
        const [c] = f.calls;
        expect(c.method).toBe('POST');
        const u = new URL(c.url);
        expect(u.origin + u.pathname).toBe('https://api.deepgram.com/v1/listen');
        expect(Object.fromEntries(u.searchParams)).toEqual({ model: 'nova-3', smart_format: 'true', detect_language: 'true' });
        expect(c.headers.authorization).toBe('Token dg-key');
        expect(c.headers['content-type']).toBe('audio/ogg');
        expect(Buffer.from(c.body as Uint8Array).equals(audio)).toBe(true);
    });

    it('passes a set language and model instead of detection', async () => {
        const f = mockFetch([jsonReply({ results: { channels: [{ alternatives: [{ transcript: 'hello' }] }] } })]);
        const out = await deepgramTranscribe({ apiKey: 'k', sttModel: 'nova-2' }, { audio, mimeType: 'audio/wav', fileName: 'a.wav', language: 'en' }, f);
        expect(out).toEqual({ text: 'hello', language: 'en' });
        const q = new URL(f.calls[0].url).searchParams;
        expect(q.get('language')).toBe('en');
        expect(q.get('model')).toBe('nova-2');
        expect(q.has('detect_language')).toBe(false);
    });

    it('throws with the status on an error', async () => {
        const f = mockFetch([new Response('{"err_code":"INVALID_AUTH"}', { status: 401 })]);
        await expect(deepgramTranscribe({ apiKey: 'bad' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f)).rejects.toThrow(/Deepgram: HTTP 401.*INVALID_AUTH/);
    });

    it('speaks with /v1/speak as 24 kHz linear16 WAV', async () => {
        const wav = wavFixture(10);
        // A streamed header: data size 0xFFFFFFFF.
        wav.writeUInt32LE(0xffffffff, 40);
        const f = mockFetch([new Response(new Uint8Array(wav), { headers: { 'Content-Type': 'audio/wav' } })]);
        const out = await deepgramSynthesize({ apiKey: 'dg-key', ttsVoice: 'aura-2-andromeda-en' }, 'Hello there.', f);
        const [c] = f.calls;
        const u = new URL(c.url);
        expect(u.origin + u.pathname).toBe('https://api.deepgram.com/v1/speak');
        expect(Object.fromEntries(u.searchParams)).toEqual({ model: 'aura-2-andromeda-en', encoding: 'linear16', container: 'wav', sample_rate: '24000' });
        expect(c.headers.authorization).toBe('Token dg-key');
        expect(c.headers['content-type']).toBe('application/json');
        expect(bodyJson(c)).toEqual({ text: 'Hello there.' });
        const w = parseWav(out);
        expect(w.sampleRate).toBe(24000);
        expect(w.data.length).toBe(20);
        expect(out.readUInt32LE(40)).toBe(20);
    });

    it('defaults to the aura-2-thalia-en voice', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture()))]);
        await deepgramSynthesize({ apiKey: 'k' }, 'Hi', f);
        expect(new URL(f.calls[0].url).searchParams.get('model')).toBe('aura-2-thalia-en');
    });
});
