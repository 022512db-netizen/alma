import { describe, expect, it } from 'vitest';
import { mimoHost, mimoStyleTag, mimoSynthesize, mimoTranscribe } from './mimo';
import { parseWav, pcm16ToWav } from './wav';
import { bodyJson, jsonReply, mockFetch, wavFixture } from './testutil';

const ok = (content: string) => jsonReply({ id: 'c', object: 'chat.completion', choices: [{ index: 0, message: { role: 'assistant', content }, finish_reason: 'stop' }] });

describe('mimo (Xiaomi MiMo)', () => {
    it('picks the host by key: pay-as-you-go, or a Token Plan cluster', () => {
        expect(mimoHost('sk-abc', undefined)).toBe('https://api.xiaomimimo.com');
        expect(mimoHost('sk-abc', 'sgp')).toBe('https://api.xiaomimimo.com');
        expect(mimoHost('tp-abc', undefined)).toBe('https://token-plan-cn.xiaomimimo.com');
        expect(mimoHost('tp-abc', 'sgp')).toBe('https://token-plan-sgp.xiaomimimo.com');
        expect(mimoHost('ttp-abc', 'ams')).toBe('https://token-plan-ams.xiaomimimo.com');
        expect(mimoHost('tp-abc', 'nope')).toBe('https://token-plan-cn.xiaomimimo.com');
    });

    it('transcribes with mimo-v2.5-asr: a WAV made 16 kHz mono as an input_audio data URI', async () => {
        const stereo48k = pcm16ToWav(Buffer.alloc(48000 * 2 * 2), 48000, 2);
        const f = mockFetch([ok(' 你好，世界 ')]);
        const out = await mimoTranscribe({ apiKey: 'sk-m' }, { audio: stereo48k, mimeType: 'audio/wav', fileName: 'a.wav', language: 'zh' }, f);
        expect(out).toEqual({ text: '你好，世界', language: 'zh' });
        const [c] = f.calls;
        expect(c.url).toBe('https://api.xiaomimimo.com/v1/chat/completions');
        expect(c.headers.authorization).toBe('Bearer sk-m');
        expect(c.headers['content-type']).toBe('application/json');
        const body = bodyJson(c);
        expect(body.model).toBe('mimo-v2.5-asr');
        expect(body.asr_options).toEqual({ language: 'zh' });
        const part = body.messages[0].content[0];
        expect(body.messages[0].role).toBe('user');
        expect(part.type).toBe('input_audio');
        const m = /^data:audio\/wav;base64,(.+)$/.exec(part.input_audio.data);
        expect(m).not.toBeNull();
        const sent = parseWav(Buffer.from(m![1], 'base64'));
        expect(sent.sampleRate).toBe(16000);
        expect(sent.channels).toBe(1);
    });

    it('sends MP3 as it is and lets the model detect a language it does not name', async () => {
        const mp3 = Buffer.from('ID3-mp3');
        const f = mockFetch([ok('bonjour')]);
        const out = await mimoTranscribe({ apiKey: 'tp-x', region: 'ams', sttModel: 'mimo-v2.5-asr' }, { audio: mp3, mimeType: 'audio/mpeg', fileName: 'a.mp3', language: 'fr' }, f);
        expect(out.text).toBe('bonjour');
        const body = bodyJson(f.calls[0]);
        expect(f.calls[0].url).toBe('https://token-plan-ams.xiaomimimo.com/v1/chat/completions');
        expect(body.asr_options).toEqual({ language: 'auto' });
        expect(body.messages[0].content[0].input_audio.data).toBe(`data:audio/mpeg;base64,${mp3.toString('base64')}`);
    });

    it('says which recordings it takes, without a call', async () => {
        const f = mockFetch([]);
        await expect(mimoTranscribe({ apiKey: 'k' }, { audio: Buffer.from('OggS'), mimeType: 'audio/ogg', fileName: 'v.ogg' }, f)).rejects.toThrow('WAV or MP3');
        expect(f.calls).toHaveLength(0);
    });

    it('speaks with mimo-v2.5-tts: the text as the assistant message, the style as the user message', async () => {
        const wav = wavFixture(6);
        const f = mockFetch([jsonReply({ choices: [{ message: { role: 'assistant', content: null, audio: { id: 'a', data: wav.toString('base64'), expires_at: null, transcript: null } } }] })]);
        const out = await mimoSynthesize({ apiKey: 'sk-m', ttsVoice: '冰糖', ttsInstructions: '温柔，语速慢一点' }, '晚安', f);
        expect(parseWav(out).data.length).toBe(12);
        const [c] = f.calls;
        expect(c.url).toBe('https://api.xiaomimimo.com/v1/chat/completions');
        expect(c.headers.authorization).toBe('Bearer sk-m');
        expect(bodyJson(c)).toEqual({
            model: 'mimo-v2.5-tts',
            messages: [
                { role: 'user', content: '温柔，语速慢一点' },
                { role: 'assistant', content: '（温柔 语速慢一点）晚安' },
            ],
            audio: { format: 'wav', voice: '冰糖' },
        });
    });

    it('leaves out the style and the voice when none is set (the model’s own default voice)', async () => {
        const f = mockFetch([jsonReply({ choices: [{ message: { audio: { data: wavFixture(2).toString('base64') } } }] })]);
        await mimoSynthesize({ apiKey: 'sk-m' }, 'Hi', f);
        expect(bodyJson(f.calls[0])).toEqual({ model: 'mimo-v2.5-tts', messages: [{ role: 'assistant', content: 'Hi' }], audio: { format: 'wav' } });
    });

    it('reports the API error, and the region for a refused Token Plan key', async () => {
        const f = mockFetch([
            jsonReply({ error: { code: '400', message: 'Param Incorrect', type: 'invalid_request_error' } }, 400),
            jsonReply({ error: { message: 'Invalid API Key' } }, 401),
            jsonReply({ choices: [{ message: { content: '' } }] }),
        ]);
        await expect(mimoSynthesize({ apiKey: 'sk-m' }, 'x', f)).rejects.toThrow('Xiaomi MiMo: HTTP 400 400: Param Incorrect (model mimo-v2.5-tts)');
        await expect(mimoSynthesize({ apiKey: 'tp-m' }, 'x', f)).rejects.toThrow(/HTTP 401 Invalid API Key \(a Token Plan key needs its cluster/);
        await expect(mimoSynthesize({ apiKey: 'sk-m' }, 'x', f)).rejects.toThrow('no audio in the response');
    });
    it('puts a short style at the start of the spoken text as a (style) tag, a long direction only in the user message', () => {
        expect(mimoStyleTag('温柔，语速慢一点。')).toBe('（温柔 语速慢一点）');
        expect(mimoStyleTag(' Sad,  tired ')).toBe('(Sad tired)');
        expect(mimoStyleTag('悲伤、哽咽、哭腔')).toBe('（悲伤 哽咽 哭腔）');
        expect(mimoStyleTag(undefined)).toBe('');
        expect(mimoStyleTag('   ')).toBe('');
        expect(mimoStyleTag('(唱歌)')).toBe('');
        expect(mimoStyleTag('Warm and calm, unhurried, with a gentle smile in the voice and a soft finish')).toBe('');
    });
    it('keeps a sentence out of the tag, where MiMo would read it aloud (Discord: 慕慕珍珍)', () => {
        expect(mimoStyleTag('用极度悲伤、哽咽的语气朗读，带着哭腔，语速缓慢、气息不稳')).toBe('');
        expect(mimoStyleTag('用极度悲伤、哽咽的语气朗读')).toBe('');
        expect(mimoStyleTag('温柔：慢一点')).toBe('');
        expect(mimoStyleTag('a b c d e')).toBe('');
    });
});
