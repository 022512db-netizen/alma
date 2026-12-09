import { describe, expect, it } from 'vitest';
import { gladiaTranscribe } from './gladia';
import { bodyJson, jsonReply, mockFetch } from './testutil';

// Mocked from Gladia's v2 API reference (no live key): upload, init, poll, delete.
const audio = Buffer.from('OggS-voice');
const noSleep = async () => undefined;

describe('gladia speech-to-text', () => {
    it('uploads, starts the job, polls and deletes it', async () => {
        const f = mockFetch([
            jsonReply({ audio_url: 'https://api.gladia.io/file/a1', audio_metadata: {} }),
            jsonReply({ id: 'j1', result_url: 'https://api.gladia.io/v2/pre-recorded/j1' }, 201),
            jsonReply({ id: 'j1', status: 'processing' }),
            jsonReply({ id: 'j1', status: 'done', result: { transcription: { full_transcript: ' Hola. ', languages: ['es', 'en'] } } }),
            new Response(null, { status: 202 }),
        ]);
        const out = await gladiaTranscribe({ apiKey: 'gl-key' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep });
        expect(out).toEqual({ text: 'Hola.', language: 'es' });
        expect(f.calls.map(c => `${c.method} ${c.url}`)).toEqual([
            'POST https://api.gladia.io/v2/upload',
            'POST https://api.gladia.io/v2/pre-recorded',
            'GET https://api.gladia.io/v2/pre-recorded/j1',
            'GET https://api.gladia.io/v2/pre-recorded/j1',
            'DELETE https://api.gladia.io/v2/pre-recorded/j1',
        ]);
        for (const c of f.calls) expect(c.headers['x-gladia-key']).toBe('gl-key');
        const file = (f.calls[0].body as FormData).get('audio') as File;
        expect(file.name).toBe('v.ogg');
        expect(Buffer.from(await file.arrayBuffer()).equals(audio)).toBe(true);
        expect(bodyJson(f.calls[1])).toEqual({ audio_url: 'https://api.gladia.io/file/a1', model: 'solaria-1' });
    });

    it('sends the language and the model set', async () => {
        const f = mockFetch([
            jsonReply({ audio_url: 'a' }),
            jsonReply({ id: 'j2' }, 201),
            jsonReply({ id: 'j2', status: 'done', result: { transcription: { full_transcript: 'Hallo', languages: [] } } }),
            new Response(null, { status: 202 }),
        ]);
        const out = await gladiaTranscribe({ apiKey: 'k', sttModel: 'solaria-3' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg', language: 'de' }, f, { sleep: noSleep });
        expect(out).toEqual({ text: 'Hallo', language: 'de' });
        expect(bodyJson(f.calls[1])).toEqual({ audio_url: 'a', model: 'solaria-3', language_config: { languages: ['de'], code_switching: false } });
    });

    it('reports a failed job and still deletes it', async () => {
        const f = mockFetch([jsonReply({ audio_url: 'a' }), jsonReply({ id: 'j3' }, 201), jsonReply({ id: 'j3', status: 'error', error_code: 500 }), new Response(null, { status: 202 })]);
        await expect(gladiaTranscribe({ apiKey: 'k' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow('Gladia: transcription failed (500)');
        expect(f.calls[3].method).toBe('DELETE');
    });

    it("answers Gladia's own error with nothing to delete", async () => {
        const f = mockFetch([jsonReply({ timestamp: 't', path: '/v2/upload', request_id: 'r', statusCode: 401, message: 'Invalid or missing x-gladia-key' }, 401)]);
        await expect(gladiaTranscribe({ apiKey: 'bad' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow(
            'Gladia: HTTP 401 Invalid or missing x-gladia-key'
        );
        expect(f.calls).toHaveLength(1);
    });
});
