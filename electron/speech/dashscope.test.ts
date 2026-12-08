import { describe, expect, it } from 'vitest';
import { dashscopeSynthesize, dashscopeTranscribe } from './dashscope';
import { parseWav } from './wav';
import { bodyJson, jsonReply, mockFetch, wavFixture } from './testutil';

const audio = Buffer.from('RIFF-voice');

describe('dashscope (Qwen)', () => {
    it('transcribes with qwen3-asr-flash as a data URI', async () => {
        const f = mockFetch([
            jsonReply({
                output: { choices: [{ finish_reason: 'stop', message: { role: 'assistant', content: [{ text: '欢迎使用阿里云。' }], annotations: [{ language: 'zh', type: 'audio_info' }] } }] },
                request_id: 'r',
            }),
        ]);
        const out = await dashscopeTranscribe({ apiKey: 'sk-ds' }, { audio, mimeType: 'audio/wav', fileName: 'a.wav' }, f);
        expect(out).toEqual({ text: '欢迎使用阿里云。', language: 'zh' });
        const [c] = f.calls;
        expect(c.method).toBe('POST');
        expect(c.url).toBe('https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation');
        expect(c.headers.authorization).toBe('Bearer sk-ds');
        expect(c.headers['content-type']).toBe('application/json');
        expect(bodyJson(c)).toEqual({
            model: 'qwen3-asr-flash',
            input: { messages: [{ role: 'user', content: [{ audio: `data:audio/wav;base64,${audio.toString('base64')}` }] }] },
            parameters: { asr_options: { enable_itn: false } },
        });
    });

    it('uses the Singapore host and passes the language', async () => {
        const f = mockFetch([jsonReply({ output: { choices: [{ message: { content: [{ text: 'hi' }] } }] } })]);
        const out = await dashscopeTranscribe({ apiKey: 'k', region: 'intl' }, { audio, mimeType: 'audio/ogg', fileName: 'v.ogg', language: 'en' }, f);
        expect(out).toEqual({ text: 'hi', language: 'en' });
        expect(f.calls[0].url).toBe('https://dashscope-intl.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation');
        expect(bodyJson(f.calls[0]).parameters).toEqual({ asr_options: { enable_itn: false, language: 'en' } });
    });

    it('reports code and message on an error', async () => {
        const f = mockFetch([jsonReply({ code: 'InvalidApiKey', message: 'Invalid API-key provided.', request_id: 'r' }, 401)]);
        await expect(dashscopeTranscribe({ apiKey: 'bad' }, { audio, mimeType: 'audio/wav', fileName: 'a.wav' }, f)).rejects.toThrow(
            'DashScope: HTTP 401 InvalidApiKey: Invalid API-key provided.'
        );
    });

    it('speaks with qwen3-tts-flash and downloads the audio url without the key', async () => {
        const url = 'http://dashscope-result-bj.oss-cn-beijing.aliyuncs.com/x.wav?Expires=1&Signature=s';
        const f = mockFetch([
            jsonReply({ output: { finish_reason: 'stop', audio: { url, id: 'audio_1', expires_at: 1 } }, usage: { characters: 5 }, request_id: 'r' }),
            new Response(new Uint8Array(wavFixture(4))),
        ]);
        const out = await dashscopeSynthesize({ apiKey: 'sk-ds', ttsVoice: 'Ethan' }, '你好世界', f);
        const [c, dl] = f.calls;
        expect(c.url).toBe('https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation');
        expect(c.headers.authorization).toBe('Bearer sk-ds');
        expect(bodyJson(c)).toEqual({ model: 'qwen3-tts-flash', input: { text: '你好世界', voice: 'Ethan' } });
        expect(dl.url).toBe(url);
        expect(dl.method).toBe('GET');
        expect(dl.headers.authorization).toBeUndefined();
        expect(parseWav(out).data.length).toBe(8);
    });

    it('fails when the response has no audio url', async () => {
        const f = mockFetch([jsonReply({ output: { finish_reason: 'stop' } })]);
        await expect(dashscopeSynthesize({ apiKey: 'k' }, 'x', f)).rejects.toThrow(/no audio url/);
    });
});
