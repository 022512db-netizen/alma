import { describe, expect, it } from 'vitest';
import { deepgramSpeakPath, deepgramSynthesize, deepgramTranscribe } from './deepgram';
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

    // X: @gpt666666 — flux-chiaying-zh said nothing: Flux TTS voices are served
    // only on /v2/speak, and /v1/speak refused them.
    it('speaks a Flux voice with /v2/speak, same body and audio query', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(6)), { headers: { 'Content-Type': 'audio/wav' } })]);
        const out = await deepgramSynthesize({ apiKey: 'dg-key', ttsVoice: ' flux-chiaying-zh ' }, '你好。', f);
        const [c] = f.calls;
        const u = new URL(c.url);
        expect(u.origin + u.pathname).toBe('https://api.deepgram.com/v2/speak');
        expect(Object.fromEntries(u.searchParams)).toEqual({ model: 'flux-chiaying-zh', encoding: 'linear16', container: 'wav', sample_rate: '24000' });
        expect(c.method).toBe('POST');
        expect(c.headers.authorization).toBe('Token dg-key');
        expect(bodyJson(c)).toEqual({ text: '你好。' });
        expect(parseWav(out).data.length).toBe(12);
    });

    it('routes by model: aura on v1, flux on v2', () => {
        expect(deepgramSpeakPath('aura-2-thalia-en')).toBe('/v1/speak');
        expect(deepgramSpeakPath('aura-asteria-en')).toBe('/v1/speak');
        expect(deepgramSpeakPath('flux-haley-en')).toBe('/v2/speak');
        expect(deepgramSpeakPath('FLUX-bo-zh')).toBe('/v2/speak');
    });

    it("says Deepgram's own error, legacy and modern shapes", async () => {
        const legacy = mockFetch([new Response('{"err_code":"INVALID_MODEL","err_msg":"Flux models are not available on /v1/speak","request_id":"r"}', { status: 400 })]);
        await expect(deepgramSynthesize({ apiKey: 'k' }, 'hi', legacy)).rejects.toThrow('Deepgram: HTTP 400 INVALID_MODEL: Flux models are not available on /v1/speak');
        const modern = mockFetch([new Response('{"category":"INVALID_QUERY_PARAMETER","message":"Must be a flux-* model","details":"x","request_id":"r"}', { status: 400 })]);
        await expect(deepgramSynthesize({ apiKey: 'k', ttsVoice: 'flux-x-en' }, 'hi', modern)).rejects.toThrow('Deepgram: HTTP 400 INVALID_QUERY_PARAMETER: Must be a flux-* model');
        const text = mockFetch([new Response('Bad gateway', { status: 502 })]);
        await expect(deepgramSynthesize({ apiKey: 'k' }, 'hi', text)).rejects.toThrow('Deepgram: HTTP 502 Bad gateway');
    });

    it('refuses a Flux STT model for a recording, without a request', async () => {
        const f = mockFetch([]);
        await expect(deepgramTranscribe({ apiKey: 'k', sttModel: 'flux-general-multi' }, { audio, mimeType: 'audio/wav', fileName: 'a.wav' }, f)).rejects.toThrow(
            /flux-general-multi is a Flux model.*live stream.*nova-3/
        );
        expect(f.calls).toHaveLength(0);
    });
});
