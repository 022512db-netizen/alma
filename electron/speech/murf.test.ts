import { describe, expect, it } from 'vitest';
import { murfSynthesize } from './murf';
import { parseWav } from './wav';
import { bodyJson, jsonReply, mockFetch, wavFixture } from './testutil';

// Mocked from Murf's stream API reference (no live key).
describe('murf text-to-speech', () => {
    it('posts the documented body and returns the WAV', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(6)), { headers: { 'Content-Type': 'audio/wav' } })]);
        const out = await murfSynthesize({ apiKey: 'murf-key' }, 'Hello there.', f);
        const [c] = f.calls;
        expect(c.method).toBe('POST');
        expect(c.url).toBe('https://global.api.murf.ai/v1/speech/stream');
        expect(c.headers['api-key']).toBe('murf-key');
        expect(c.headers['content-type']).toBe('application/json');
        expect(bodyJson(c)).toEqual({ text: 'Hello there.', voiceId: 'en-US-natalie', model: 'falcon-2.1', locale: 'en-US', format: 'WAV', sampleRate: 24000, channelType: 'MONO' });
        expect(parseWav(out).data.length).toBe(12);
    });

    it('takes the voice and model set', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(2)))]);
        await murfSynthesize({ apiKey: 'k', ttsVoice: 'Tao', ttsModel: 'falcon-2' }, '你好', f);
        expect(bodyJson(f.calls[0])).toMatchObject({ voiceId: 'Tao', model: 'falcon-2', locale: 'zh-CN' });
    });

    it("reports Murf's own error", async () => {
        const f = mockFetch([jsonReply({ errorMessage: 'Invalid voice id', errorCode: 400 }, 400)]);
        await expect(murfSynthesize({ apiKey: 'k', ttsVoice: 'nope' }, 'x', f)).rejects.toThrow('Murf: HTTP 400 Invalid voice id');
    });

    it('reads a bare voice in the locale of the text (Discord: 慕慕珍珍)', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(2))), new Response(new Uint8Array(wavFixture(2)))]);
        await murfSynthesize({ apiKey: 'k', ttsVoice: 'Judith' }, 'Your baggage is through.', f);
        await murfSynthesize({ apiKey: 'k', ttsVoice: 'fr-FR-axel' }, 'Bonjour.', f);
        expect(bodyJson(f.calls[0])).toMatchObject({ voiceId: 'Judith', locale: 'en-US' });
        expect(bodyJson(f.calls[1])).toMatchObject({ voiceId: 'fr-FR-axel', locale: 'fr-FR' });
    });

    it('sends Gen3 to the generate endpoint and fetches the audio it links', async () => {
        const f = mockFetch([jsonReply({ audioFile: 'https://murf.example/a.wav', audioLengthInSeconds: 1 }), new Response(new Uint8Array(wavFixture(4)))]);
        const out = await murfSynthesize({ apiKey: 'k', ttsVoice: 'Natalie', ttsModel: 'GEN3' }, 'Welcome to the course.', f);
        expect(f.calls[0].url).toBe('https://api.murf.ai/v1/speech/generate');
        expect(f.calls[0].headers['api-key']).toBe('k');
        expect(bodyJson(f.calls[0])).toEqual({ text: 'Welcome to the course.', voiceId: 'Natalie', locale: 'en-US', modelVersion: 'GEN3', format: 'WAV', sampleRate: 24000, channelType: 'MONO' });
        expect(f.calls[1].url).toBe('https://murf.example/a.wav');
        expect(parseWav(out).data.length).toBe(8);
    });

    it('takes Gen3 audio sent inline, and reports a reply with none', async () => {
        const f = mockFetch([jsonReply({ encodedAudio: wavFixture(3).toString('base64') }), jsonReply({ warning: 'x' })]);
        const out = await murfSynthesize({ apiKey: 'k', ttsModel: 'gen3' }, 'Hi.', f);
        expect(parseWav(out).data.length).toBe(6);
        await expect(murfSynthesize({ apiKey: 'k', ttsModel: 'Gen 3' }, 'Hi.', f)).rejects.toThrow('no audio in the reply');
    });
});
