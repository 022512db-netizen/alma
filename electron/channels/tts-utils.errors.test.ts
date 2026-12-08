import { beforeEach, describe, expect, it, vi } from 'vitest';

const engine = vi.hoisted(() => ({ canSynthesizeNow: vi.fn(), synthesizeSpeechWav: vi.fn() }));
vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('../tts/sherpa/engine', () => engine);
import { textToSpeech } from './tts-utils';

// X: @gpt666666 — `alma tts` with a Deepgram Flux voice answered a bare 500
// ("TTS generation failed"): textToSpeech dropped the provider's error.
describe('textToSpeech errors', () => {
    beforeEach(() => {
        engine.canSynthesizeNow.mockReset().mockResolvedValue(true);
        engine.synthesizeSpeechWav.mockReset().mockRejectedValue(new Error('Deepgram: HTTP 400 INVALID_MODEL: no such model'));
    });

    it("is null for the bots' voice replies", async () => {
        expect(await textToSpeech('hi')).toBeNull();
    });

    it('lets the error through when asked (/api/tts/generate)', async () => {
        await expect(textToSpeech('hi', { throwErrors: true })).rejects.toThrow('Deepgram: HTTP 400 INVALID_MODEL: no such model');
    });

    it('is still null with no voice at all', async () => {
        engine.canSynthesizeNow.mockResolvedValue(false);
        expect(await textToSpeech('hi', { throwErrors: true })).toBeNull();
        expect(engine.synthesizeSpeechWav).not.toHaveBeenCalled();
    });
});
