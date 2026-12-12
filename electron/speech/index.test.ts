import { describe, expect, it } from 'vitest';
import { audioMimeType, cloudTtsReady, splitForProvider, sttProviderFrom, synthesizeCloudWav, testSpeechInput, transcribeCloud, ttsProviderFrom } from './index';
import { concatWavs, parseWav, pcm16ToWav } from './wav';
import { bodyJson, fakeSocketOpener, jsonReply, mockFetch, wavFixture } from './testutil';
import type { DoubaoSocket } from './doubao-stream';
import { resetSpeechStyleCache } from './style';

const audio = Buffer.from('OggS');

describe('provider settings', () => {
    it('picks a provider only when chosen and keyed', () => {
        expect(sttProviderFrom(null)).toBeNull();
        expect(sttProviderFrom({ whisper: { provider: 'local' } })).toBeNull();
        expect(sttProviderFrom({ whisper: { provider: 'deepgram' } })).toBeNull();
        expect(sttProviderFrom({ whisper: { provider: 'deepgram' }, speechProviders: { deepgram: { apiKey: '  ' } } })).toBeNull();
        expect(sttProviderFrom({ whisper: { provider: 'deepgram' }, speechProviders: { deepgram: { apiKey: ' k ', sttModel: '' } } })).toEqual({
            id: 'deepgram',
            config: { apiKey: 'k', appId: undefined, region: undefined, sttModel: undefined, ttsModel: undefined, ttsVoice: undefined, ttsResource: undefined },
        });
        // The legacy tts.provider values stay on-device.
        for (const provider of ['elevenlabs', 'openai', 'local', 'qwen', undefined]) {
            expect(ttsProviderFrom({ tts: { provider }, speechProviders: { deepgram: { apiKey: 'k' } } })).toBeNull();
        }
        expect(ttsProviderFrom({ tts: { provider: 'doubao' }, speechProviders: { doubao: { apiKey: 't', appId: '1' } } })?.config.appId).toBe('1');
    });

    // X: @gpt666666 — Settings → Voice clears a field by saving null (or ""
    // from an older client): the provider's default is used, not the old value.
    it('reads a cleared model, voice or style as unset', async () => {
        const saved = JSON.parse(
            '{"whisper":{"provider":"dashscope"},"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"sk","sttModel":null,"ttsModel":null,"ttsVoice":"","ttsInstructions":null,"ttsAutoInstructions":null}}}'
        );
        expect(ttsProviderFrom(saved)?.config).toMatchObject({ sttModel: undefined, ttsModel: undefined, ttsVoice: undefined, ttsInstructions: undefined, ttsAutoInstructions: undefined });
        const f = mockFetch([
            jsonReply({ output: { choices: [{ message: { content: [{ text: '你好' }] } }] } }),
            jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }),
            new Response(new Uint8Array(wavFixture(2))),
        ]);
        await transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg', language: null }, { settings: () => saved, fetch: f });
        expect(bodyJson(f.calls[0]).model).toBe('qwen3-asr-flash');
        await synthesizeCloudWav('晚安。', { settings: () => saved, fetch: f });
        expect(bodyJson(f.calls[1])).toEqual({ model: 'qwen3-tts-flash', input: { text: '晚安。', voice: 'Cherry' } });
    });
});

describe('transcribeCloud', () => {
    it('transcribes with Xiaomi MiMo', async () => {
        const settings = () => ({ whisper: { provider: 'mimo', language: 'en' }, speechProviders: { mimo: { apiKey: 'sk-k' } } });
        const f = mockFetch([jsonReply({ choices: [{ message: { content: 'hello' } }] })]);
        const wav = pcm16ToWav(Buffer.alloc(3200), 16000);
        expect(await transcribeCloud(wav, { mimeType: 'audio/wav', fileName: 'v.wav' }, { settings, fetch: f })).toEqual({ text: 'hello', language: 'en' });
        expect(f.calls[0].url).toBe('https://api.xiaomimimo.com/v1/chat/completions');
        expect(bodyJson(f.calls[0])).toMatchObject({ model: 'mimo-v2.5-asr', asr_options: { language: 'en' } });
    });

    it('answers null when no provider is picked, without fetching', async () => {
        const f = mockFetch([]);
        expect(await transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg' }, { settings: () => ({ whisper: { provider: 'local' } }), fetch: f })).toBeNull();
        expect(f.calls).toHaveLength(0);
    });

    it('uses whisper.language unless told one, and normalizes the answer', async () => {
        const settings = () => ({ whisper: { provider: 'deepgram', language: 'ja' }, speechProviders: { deepgram: { apiKey: 'k' } } });
        const f = mockFetch([
            jsonReply({ results: { channels: [{ detected_language: 'ja', alternatives: [{ transcript: 'こんにちは' }] }] } }),
            jsonReply({ results: { channels: [{ detected_language: 'zh-TW', alternatives: [{ transcript: '你好' }] }] } }),
        ]);
        expect(await transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg' }, { settings, fetch: f })).toEqual({ text: 'こんにちは', language: 'ja' });
        expect(new URL(f.calls[0].url).searchParams.get('language')).toBe('ja');
        expect(await transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg', language: 'auto' }, { settings, fetch: f })).toEqual({ text: '你好', language: 'zh' });
        expect(new URL(f.calls[1].url).searchParams.get('detect_language')).toBe('true');
    });

    it('routes to each provider', async () => {
        const cases: Array<[string, object, string]> = [
            ['soniox', {}, 'https://api.soniox.com/v1/files'],
            ['dashscope', { region: 'intl' }, 'https://dashscope-intl.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation'],
            ['doubao', {}, 'https://openspeech.bytedance.com/api/v3/auc/bigmodel/recognize/flash'],
            ['assemblyai', {}, 'https://api.assemblyai.com/v2/upload'],
            ['assemblyai', { region: 'eu' }, 'https://api.eu.assemblyai.com/v2/upload'],
            ['gladia', {}, 'https://api.gladia.io/v2/upload'],
            ['openai-compatible', { baseUrl: 'http://localhost:8000/v1/' }, 'http://localhost:8000/v1/audio/transcriptions'],
        ];
        for (const [id, extra, url] of cases) {
            const f = mockFetch([new Response('{}', { status: 500 })]);
            const settings = () => ({ whisper: { provider: id }, speechProviders: { [id]: { apiKey: 'k', ...extra } } });
            await expect(transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg' }, { settings, fetch: f })).rejects.toThrow();
            expect(f.calls[0].url).toBe(url);
        }
    });
});

describe('synthesizeCloudWav', () => {
    it('reads with CosyVoice through the DashScope socket', async () => {
        const dashscopeOpen = fakeSocketOpener((data, sock) => {
            if (typeof data !== 'string') return;
            const ev = JSON.parse(data);
            if (ev.header.action === 'run-task') sock.reply({ header: { event: 'task-started' }, payload: {} });
            if (ev.header.action === 'finish-task') {
                sock.audio(Buffer.alloc(240));
                sock.reply({ header: { event: 'task-finished' }, payload: {} });
            }
        });
        const settings = () => ({ tts: { provider: 'dashscope' }, speechProviders: { dashscope: { apiKey: 'k', ttsModel: 'cosyvoice-v3-plus' } } });
        const out = await synthesizeCloudWav('你好', { settings, fetch: mockFetch([]), dashscopeOpen });
        expect(parseWav(out!).data.length).toBe(240);
        expect(dashscopeOpen.opened[0].sock.events[0].payload.parameters.voice).toBe('longanyang');
    });

    // X: @gpt666666 — Xiaomi MiMo, with a speaking style typed in or matched to the message.
    it('reads with Xiaomi MiMo in the style set, or one matched to the whole message', async () => {
        resetSpeechStyleCache();
        const mimoReply = () => jsonReply({ choices: [{ message: { audio: { data: wavFixture(2).toString('base64') } } }] });
        const f = mockFetch([mimoReply(), mimoReply(), mimoReply()]);
        const base = { apiKey: 'tp-k', region: 'sgp', ttsVoice: 'Mia', ttsInstructions: 'Calm' };
        let settings = () => ({ tts: { provider: 'mimo' }, speechProviders: { mimo: base } });
        const asked: string[] = [];
        const styleText = async (_s: string, prompt: string) => {
            asked.push(prompt);
            return 'Cheerful, quick';
        };
        await synthesizeCloudWav('Hello there.', { settings, fetch: f, styleText }, { context: 'Hello there. Great news!' });
        expect(f.calls[0].url).toBe('https://token-plan-sgp.xiaomimimo.com/v1/chat/completions');
        expect(bodyJson(f.calls[0]).messages).toEqual([
            { role: 'user', content: 'Calm' },
            { role: 'assistant', content: '(Calm)Hello there.' },
        ]);
        expect(asked).toEqual([]);
        settings = () => ({ tts: { provider: 'mimo' }, speechProviders: { mimo: { ...base, ttsAutoInstructions: true } } });
        await synthesizeCloudWav('Hello there.', { settings, fetch: f, styleText }, { context: 'Hello there. Great news!' });
        await synthesizeCloudWav('Great news!', { settings, fetch: f, styleText }, { context: 'Hello there. Great news!' });
        expect(asked).toEqual(['Hello there. Great news!']);
        expect(bodyJson(f.calls[1]).messages[0]).toEqual({ role: 'user', content: 'Cheerful, quick' });
        expect(bodyJson(f.calls[2]).messages[0]).toEqual({ role: 'user', content: 'Cheerful, quick' });
    });

    it('falls back to the style set when none is matched, and asks for none where the model takes none', async () => {
        resetSpeechStyleCache();
        const ok = () => [jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }), new Response(new Uint8Array(wavFixture(2)))];
        const f = mockFetch([...ok(), ...ok()]);
        let asked = 0;
        const styleText = async () => {
            asked++;
            return null;
        };
        const cfg = { apiKey: 'k', ttsModel: 'qwen-audio-3.1-tts-next', ttsInstructions: '一位女性温柔地说', ttsAutoInstructions: true };
        await synthesizeCloudWav('晚安。', { settings: () => ({ tts: { provider: 'dashscope' }, speechProviders: { dashscope: cfg } }), fetch: f, styleText });
        expect(bodyJson(f.calls[0]).input.text_prompt).toBe('一位女性温柔地说：“晚安。”');
        expect(asked).toBe(1);
        await synthesizeCloudWav('晚安。', { settings: () => ({ tts: { provider: 'dashscope' }, speechProviders: { dashscope: { ...cfg, ttsModel: 'qwen3-tts-flash' } } }), fetch: f, styleText });
        expect(bodyJson(f.calls[2])).toEqual({ model: 'qwen3-tts-flash', input: { text: '晚安。', voice: 'Cherry' } });
        expect(asked).toBe(1);
    });

    it('answers null for the on-device voice', async () => {
        expect(await synthesizeCloudWav('hi', { settings: () => ({ tts: { provider: 'elevenlabs' } }), fetch: mockFetch([]) })).toBeNull();
    });

    // X: @gpt666666 — Murf reads aloud; AssemblyAI and Gladia only transcribe,
    // and Murf only speaks: each is picked only in its own direction.
    it('reads with Murf, and picks each provider only in the direction it serves', async () => {
        const f = mockFetch([new Response(new Uint8Array(wavFixture(4)))]);
        const keys = { murf: { apiKey: 'mk' }, assemblyai: { apiKey: 'ak' }, gladia: { apiKey: 'gk' } };
        const out = await synthesizeCloudWav('Good night.', { settings: () => ({ tts: { provider: 'murf' }, speechProviders: keys }), fetch: f });
        expect(f.calls[0].url).toBe('https://api.murf.ai/v1/speech/stream');
        expect(bodyJson(f.calls[0])).toMatchObject({ text: 'Good night.', voiceId: 'en-US-natalie', model: 'falcon-2.1' });
        expect(parseWav(out!).data.length).toBe(8);
        for (const provider of ['assemblyai', 'gladia']) {
            expect(ttsProviderFrom({ tts: { provider }, speechProviders: keys })).toBeNull();
            expect(sttProviderFrom({ whisper: { provider }, speechProviders: keys })?.id).toBe(provider);
        }
        expect(sttProviderFrom({ whisper: { provider: 'murf' }, speechProviders: keys })).toBeNull();
        expect(await transcribeCloud(audio, { mimeType: 'audio/ogg', fileName: 'v.ogg' }, { settings: () => ({ whisper: { provider: 'murf' }, speechProviders: keys }), fetch: f })).toBeNull();
        expect((await testSpeechInput('murf', { apiKey: 'mk' }, { settings: () => null, fetch: f })).ok).toBe(false);
        expect(f.calls).toHaveLength(1);
    });

    it('splits text over the provider limit and joins the audio', async () => {
        const settings = () => ({ tts: { provider: 'soniox' }, speechProviders: { soniox: { apiKey: 'k', ttsVoice: 'Maya' } } });
        const long = '这是第一句话。'.repeat(800) + ' And an English tail.';
        const f = mockFetch([new Response(new Uint8Array(wavFixture(3))), new Response(new Uint8Array(wavFixture(5)))]);
        const out = await synthesizeCloudWav(long, { settings, fetch: f });
        expect(f.calls).toHaveLength(2);
        const bodies = f.calls.map(bodyJson);
        expect(bodies[0].language).toBe('zh');
        expect(bodies[0].voice).toBe('Maya');
        expect(Array.from(bodies[0].text as string).length).toBeLessThanOrEqual(5000);
        expect(bodies.map(b => b.text).join('')).toBe(long);
        expect(parseWav(out!).data.length).toBe(16);
    });

    // X: @gpt666666 — the Read Aloud voice flux-chiaying-zh, as Settings saves it.
    it('reads with a Deepgram Flux voice through /v2/speak', async () => {
        const settings = () => ({ tts: { provider: 'deepgram' }, speechProviders: { deepgram: { apiKey: 'k', ttsVoice: 'flux-chiaying-zh' } } });
        const f = mockFetch([new Response(new Uint8Array(wavFixture(4)))]);
        const out = await synthesizeCloudWav('你好，世界。', { settings, fetch: f });
        expect(new URL(f.calls[0].url).pathname).toBe('/v2/speak');
        expect(new URL(f.calls[0].url).searchParams.get('model')).toBe('flux-chiaying-zh');
        expect(parseWav(out!).data.length).toBe(8);
    });

    it('reports readiness from the settings', async () => {
        expect(await cloudTtsReady({ settings: () => ({ tts: { provider: 'dashscope' }, speechProviders: { dashscope: { apiKey: 'k' } } }) })).toBe(true);
        expect(await cloudTtsReady({ settings: () => ({ tts: { provider: 'dashscope' } }) })).toBe(false);
        expect(
            await cloudTtsReady({
                settings: () => {
                    throw new Error('db closed');
                },
            })
        ).toBe(false);
    });
});

describe('helpers', () => {
    it('splits at sentence ends', () => {
        expect(splitForProvider('One. Two. Three.', 100)).toEqual(['One. Two. Three.']);
        expect(splitForProvider('Aaaa. Bbbb. Cccc.', 8)).toEqual(['Aaaa.', 'Bbbb.', 'Cccc.']);
        expect(splitForProvider('abcdefghij', 4)).toEqual(['abcd', 'efgh', 'ij']);
        expect(splitForProvider('  ', 4)).toEqual([]);
    });

    it('guesses voice note types', () => {
        expect(audioMimeType('voice.ogg')).toBe('audio/ogg');
        expect(audioMimeType('a.OPUS')).toBe('audio/ogg');
        expect(audioMimeType('a.mp3')).toBe('audio/mpeg');
        expect(audioMimeType('a.wav')).toBe('audio/wav');
        expect(audioMimeType('a.m4a')).toBe('audio/mp4');
    });

    it('joins WAVs of one format and refuses mixed ones', () => {
        const a = pcm16ToWav(Buffer.from([1, 0]), 24000);
        const b = pcm16ToWav(Buffer.from([2, 0, 3, 0]), 24000);
        expect(parseWav(concatWavs([a, b])).data).toEqual(Buffer.from([1, 0, 2, 0, 3, 0]));
        expect(() => concatWavs([a, pcm16ToWav(Buffer.from([1, 0]), 16000)])).toThrow(/differ/);
    });
});

/** A Doubao streaming socket whose handshake is refused. */
function refusingSocket(): DoubaoSocket {
    const handlers: Record<string, (arg?: unknown) => void> = {};
    setTimeout(() => handlers.error?.(new Error('Unexpected server response: 403')), 0);
    return {
        send() {},
        close() {},
        on(event: string, fn: (arg?: never) => void) {
            handlers[event] = fn as (arg?: unknown) => void;
        },
    } as unknown as DoubaoSocket;
}

describe('testSpeechInput', () => {
    it('passes on a silent answer, with the keys as typed over the saved ones', async () => {
        const f = mockFetch([new Response('{}', { status: 200, headers: { 'X-Api-Status-Code': '20000003' } })]);
        const saved = () => ({ whisper: { provider: 'local' }, speechProviders: { doubao: { apiKey: 'old' } } });
        expect(await testSpeechInput('doubao', { apiKey: 'new-key' }, { settings: saved, fetch: f })).toEqual({ ok: true });
        expect(f.calls[0].headers['x-api-key']).toBe('new-key');
        expect(parseWav(f.calls[0].body ? Buffer.from(JSON.parse(String(f.calls[0].body)).audio.data, 'base64') : Buffer.alloc(0)).sampleRate).toBe(16000);
    });

    it("answers the provider's refusal, and for Doubao the service its key needs", async () => {
        const f = mockFetch([new Response('requested resource not granted', { status: 403 })]);
        // The streaming recognizer refuses the key too.
        const doubaoOpen = async () => refusingSocket();
        const out = await testSpeechInput('doubao', { apiKey: 'k' }, { settings: () => null, fetch: f, doubaoOpen });
        expect(out.ok).toBe(false);
        expect(!out.ok && out.error).toMatch(/403[\s\S]*streaming: HTTP 403[\s\S]*volc\.bigasr\.auc_turbo[\s\S]*volc\.seedasr\.sauc\.duration/);
    });

    it('transcribes a sample and answers what was heard', async () => {
        const f = mockFetch([new Response(JSON.stringify({ results: { channels: [{ alternatives: [{ transcript: ' 希望你以后能够做得比我还好 ' }] }] } }), { status: 200 })]);
        const wav = pcm16ToWav(Buffer.alloc(32000), 16000);
        const out = await testSpeechInput('deepgram', { apiKey: 'k' }, { settings: () => null, fetch: f }, { audio: wav, language: 'zh' });
        expect(out).toEqual({ ok: true, text: '希望你以后能够做得比我还好' });
        expect(f.calls[0].url).toContain('language=zh');
        expect(Buffer.from(f.calls[0].body as Uint8Array).length).toBe(wav.length);
    });

    // X: @gpt666666 — a Qwen model other than qwen3-asr-flash, from Test recognition.
    it('tests a Qwen real-time model over its socket', async () => {
        const dashscopeOpen = fakeSocketOpener((data, sock) => {
            if (typeof data !== 'string') return;
            const ev = JSON.parse(data);
            if (ev.header.action === 'run-task') sock.reply({ header: { event: 'task-started' }, payload: {} });
            if (ev.header.action === 'finish-task') sock.reply({ header: { event: 'task-finished' }, payload: {} });
        });
        const f = mockFetch([]);
        expect(await testSpeechInput('dashscope', { apiKey: 'k', sttModel: 'paraformer-realtime-v2' }, { settings: () => null, fetch: f, dashscopeOpen })).toEqual({ ok: true });
        expect(dashscopeOpen.opened[0].sock.events[0].payload.parameters).toEqual({ format: 'pcm', sample_rate: 16000 });
        expect(f.calls).toHaveLength(0);
    });

    it('needs a provider and a key', async () => {
        const f = mockFetch([]);
        expect((await testSpeechInput(undefined, undefined, { settings: () => ({ whisper: { provider: 'local' } }), fetch: f })).ok).toBe(false);
        expect((await testSpeechInput('deepgram', { apiKey: ' ' }, { settings: () => null, fetch: f })).ok).toBe(false);
        expect(f.calls).toHaveLength(0);
    });
});
