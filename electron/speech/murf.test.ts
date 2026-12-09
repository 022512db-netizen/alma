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
        expect(bodyJson(c)).toEqual({ text: 'Hello there.', voiceId: 'en-US-natalie', model: 'falcon-2.1', format: 'WAV', sampleRate: 24000, channelType: 'MONO' });
        expect(parseWav(out).data.length).toBe(12);
    });

    it('takes the voice and model set', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(2)))]);
        await murfSynthesize({ apiKey: 'k', ttsVoice: 'Tao', ttsModel: 'falcon-2' }, '你好', f);
        expect(bodyJson(f.calls[0])).toMatchObject({ voiceId: 'Tao', model: 'falcon-2' });
    });

    it("reports Murf's own error", async () => {
        const f = mockFetch([jsonReply({ errorMessage: 'Invalid voice id', errorCode: 400 }, 400)]);
        await expect(murfSynthesize({ apiKey: 'k', ttsVoice: 'nope' }, 'x', f)).rejects.toThrow('Murf: HTTP 400 Invalid voice id');
    });
});
