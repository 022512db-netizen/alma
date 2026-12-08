import { describe, expect, it } from 'vitest';
import { sonioxSynthesize, sonioxTranscribe } from './soniox';
import { parseWav } from './wav';
import { bodyJson, jsonReply, mockFetch, wavFixture } from './testutil';

const audio = Buffer.from('OggS-voice');
const noSleep = async () => undefined;

describe('soniox speech-to-text', () => {
    it('uploads, transcribes, polls, reads the transcript and deletes both', async () => {
        const f = mockFetch([
            jsonReply({ id: 'file-1' }, 201),
            jsonReply({ id: 'tr-1', status: 'queued' }, 201),
            jsonReply({ id: 'tr-1', status: 'processing' }),
            jsonReply({ id: 'tr-1', status: 'completed' }),
            jsonReply({ id: 'tr-1', text: ' 你好 ', tokens: [{ text: '你', language: 'zh' }, { text: '好', language: 'zh' }] }),
            new Response(null, { status: 204 }),
            new Response(null, { status: 204 }),
        ]);
        const out = await sonioxTranscribe({ apiKey: 'sx-key' }, { audio, mimeType: 'audio/ogg', fileName: 'voice.ogg', language: 'zh' }, f, { sleep: noSleep });
        expect(out).toEqual({ text: '你好', language: 'zh' });
        expect(f.calls.map(c => `${c.method} ${c.url}`)).toEqual([
            'POST https://api.soniox.com/v1/files',
            'POST https://api.soniox.com/v1/transcriptions',
            'GET https://api.soniox.com/v1/transcriptions/tr-1',
            'GET https://api.soniox.com/v1/transcriptions/tr-1',
            'GET https://api.soniox.com/v1/transcriptions/tr-1/transcript',
            'DELETE https://api.soniox.com/v1/transcriptions/tr-1',
            'DELETE https://api.soniox.com/v1/files/file-1',
        ]);
        for (const c of f.calls) expect(c.headers.authorization).toBe('Bearer sx-key');
        const form = f.calls[0].body as FormData;
        const file = form.get('file') as File;
        expect(file.name).toBe('voice.ogg');
        expect(file.type).toBe('audio/ogg');
        expect(Buffer.from(await file.arrayBuffer()).equals(audio)).toBe(true);
        expect(f.calls[1].headers['content-type']).toBe('application/json');
        expect(bodyJson(f.calls[1])).toEqual({ model: 'stt-async-v6', file_id: 'file-1', language_hints: ['zh'] });
    });

    it('sends no language hints for auto and cleans up after an error status', async () => {
        const f = mockFetch([
            jsonReply({ id: 'file-2' }),
            jsonReply({ id: 'tr-2', status: 'error', error_type: 'invalid_audio', error_message: 'Audio could not be decoded' }),
            new Response(null, { status: 204 }),
            new Response(null, { status: 204 }),
        ]);
        await expect(sonioxTranscribe({ apiKey: 'k', sttModel: 'stt-async-v5' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow(
            'Soniox: invalid_audio: Audio could not be decoded'
        );
        expect(bodyJson(f.calls[1])).toEqual({ model: 'stt-async-v5', file_id: 'file-2' });
        expect(f.calls.slice(2).map(c => `${c.method} ${c.url}`)).toEqual([
            'DELETE https://api.soniox.com/v1/transcriptions/tr-2',
            'DELETE https://api.soniox.com/v1/files/file-2',
        ]);
    });

    it('fails on a rejected upload without deleting anything', async () => {
        const f = mockFetch([new Response('{"message":"Invalid API key"}', { status: 401 })]);
        await expect(sonioxTranscribe({ apiKey: 'bad' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow(/Soniox: HTTP 401/);
        expect(f.calls).toHaveLength(1);
    });
});

describe('soniox text-to-speech', () => {
    it('posts the documented body and returns the WAV', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(6)), { headers: { 'Content-Type': 'audio/wav' } })]);
        const out = await sonioxSynthesize({ apiKey: 'sx-key' }, 'Hello there.', 'en', f);
        const [c] = f.calls;
        expect(c.method).toBe('POST');
        expect(c.url).toBe('https://tts-rt.soniox.com/tts');
        expect(c.headers.authorization).toBe('Bearer sx-key');
        expect(c.headers['content-type']).toBe('application/json');
        expect(bodyJson(c)).toEqual({ model: 'tts-rt-v2', language: 'en', voice: 'Adrian', audio_format: 'wav', text: 'Hello there.' });
        expect(parseWav(out).data.length).toBe(12);
    });

    it('reports the JSON error', async () => {
        const f = mockFetch([jsonReply({ error_code: 400, error_type: 'invalid_request', error_message: 'Unknown voice', request_id: 'r' }, 400)]);
        await expect(sonioxSynthesize({ apiKey: 'k', ttsVoice: 'Nope' }, 'x', 'en', f)).rejects.toThrow('Soniox: HTTP 400 invalid_request: Unknown voice');
    });
});
