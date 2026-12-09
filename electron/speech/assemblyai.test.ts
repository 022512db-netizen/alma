import { describe, expect, it } from 'vitest';
import { assemblyaiTranscribe } from './assemblyai';
import { bodyJson, jsonReply, mockFetch } from './testutil';

// Mocked from AssemblyAI's API reference (no live key): upload, submit, poll, delete.
const audio = Buffer.from('OggS-voice');
const noSleep = async () => undefined;

describe('assemblyai speech-to-text', () => {
    it('uploads, submits, polls and deletes the transcript', async () => {
        const f = mockFetch([
            jsonReply({ upload_url: 'https://cdn.assemblyai.com/upload/u1' }),
            jsonReply({ id: 't1', status: 'queued' }),
            jsonReply({ id: 't1', status: 'processing' }),
            jsonReply({ id: 't1', status: 'completed', text: ' Bonjour. ', language_code: 'fr' }),
            jsonReply({ id: 't1' }),
        ]);
        const out = await assemblyaiTranscribe({ apiKey: 'aai-key' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep });
        expect(out).toEqual({ text: 'Bonjour.', language: 'fr' });
        expect(f.calls.map(c => `${c.method} ${c.url}`)).toEqual([
            'POST https://api.assemblyai.com/v2/upload',
            'POST https://api.assemblyai.com/v2/transcript',
            'GET https://api.assemblyai.com/v2/transcript/t1',
            'GET https://api.assemblyai.com/v2/transcript/t1',
            'DELETE https://api.assemblyai.com/v2/transcript/t1',
        ]);
        // The bare key, no Bearer.
        for (const c of f.calls) expect(c.headers.authorization).toBe('aai-key');
        expect(f.calls[0].headers['content-type']).toBe('application/octet-stream');
        expect(Buffer.from(f.calls[0].body as Uint8Array).equals(audio)).toBe(true);
        expect(bodyJson(f.calls[1])).toEqual({
            audio_url: 'https://cdn.assemblyai.com/upload/u1',
            speech_models: ['assemblyai-stt-3-7', 'universal-2'],
            language_detection: true,
        });
    });

    it('sends the language and the models set, to the EU host when picked', async () => {
        const f = mockFetch([
            jsonReply({ upload_url: 'https://cdn.eu.assemblyai.com/upload/u2' }),
            jsonReply({ id: 't2', status: 'completed', text: '你好', language_code: null }),
            jsonReply({ id: 't2' }),
        ]);
        const out = await assemblyaiTranscribe(
            { apiKey: 'k', region: 'eu', sttModel: 'universal-2, assemblyai-stt-3-7' },
            { audio, mimeType: 'audio/ogg', fileName: 'v.ogg', language: 'zh' },
            f,
            { sleep: noSleep }
        );
        expect(out).toEqual({ text: '你好', language: 'zh' });
        expect(f.calls.map(c => c.url)).toEqual([
            'https://api.eu.assemblyai.com/v2/upload',
            'https://api.eu.assemblyai.com/v2/transcript',
            'https://api.eu.assemblyai.com/v2/transcript/t2',
        ]);
        expect(bodyJson(f.calls[1])).toEqual({ audio_url: 'https://cdn.eu.assemblyai.com/upload/u2', speech_models: ['universal-2', 'assemblyai-stt-3-7'], language_code: 'zh' });
    });

    it('reports a failed transcript and still deletes it', async () => {
        const f = mockFetch([jsonReply({ upload_url: 'u' }), jsonReply({ id: 't3', status: 'error', error: 'Audio duration is too short.' }), jsonReply({})]);
        await expect(assemblyaiTranscribe({ apiKey: 'k' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow(
            'AssemblyAI: Audio duration is too short.'
        );
        expect(f.calls[2].method).toBe('DELETE');
    });

    it("answers AssemblyAI's own error, JSON or text, with nothing to delete", async () => {
        let f = mockFetch([jsonReply({ error: 'Invalid API key' }, 401)]);
        await expect(assemblyaiTranscribe({ apiKey: 'bad' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow('AssemblyAI: HTTP 401 Invalid API key');
        expect(f.calls).toHaveLength(1);
        f = mockFetch([new Response('Unprocessable Entity', { status: 422 })]);
        await expect(assemblyaiTranscribe({ apiKey: 'k' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg' }, f, { sleep: noSleep })).rejects.toThrow('AssemblyAI: HTTP 422 Unprocessable Entity');
    });
});
