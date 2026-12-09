import { describe, expect, it } from 'vitest';
import { dashscopeSttRoute, dashscopeSynthesize, dashscopeTextPrompt, dashscopeTranscribe, dashscopeTtsRoute, dashscopeTtsTakesInstructions } from './dashscope';
import { parseWav, pcm16ToWav } from './wav';
import { bodyJson, fakeSocketOpener, jsonReply, mockFetch, wavFixture, type FakeSocket } from './testutil';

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

// X: @gpt666666 — every Qwen speech model but qwen3-asr-flash / qwen3-tts-flash
// went to the multimodal endpoint and failed ("format" missing and the like).
describe('dashscope model families', () => {
    const noSleep = async () => {};
    /** One second of 48 kHz stereo, as a recorder may hand it over. */
    const wav48 = pcm16ToWav(Buffer.alloc(48000 * 2 * 2), 48000, 2);
    const wavReq = { audio: wav48, mimeType: 'audio/wav', fileName: 'rec.wav' };

    it('routes each model to its API', () => {
        const stt: Record<string, string> = {
            'qwen3-asr-flash': 'qwen-asr',
            'qwen3-asr-flash-2025-09-08': 'qwen-asr',
            'qwen-audio-asr': 'qwen-asr',
            'qwen-audio-3.1-asr-flash': 'qwen-audio-asr',
            'qwen-audio-3.0-asr-flash': 'qwen-audio-asr',
            'qwen-audio-3.1-asr-flash-filetrans': 'file',
            'qwen3-asr-flash-filetrans': 'file',
            'paraformer-v2': 'file',
            'paraformer-8k-v2': 'file',
            'fun-asr': 'file',
            'sensevoice-v1': 'file',
            'paraformer-realtime-v2': 'stream',
            'paraformer-realtime-8k-v2': 'stream',
            'fun-asr-realtime': 'stream',
            'fun-asr-flash-8k-realtime': 'stream',
            'gummy-realtime-v1': 'stream',
            'qwen3-asr-flash-realtime': 'realtime',
        };
        for (const [m, r] of Object.entries(stt)) expect([m, dashscopeSttRoute(m)]).toEqual([m, r]);
        const tts: Record<string, string> = {
            'qwen3-tts-flash': 'qwen-tts',
            'qwen-tts-latest': 'qwen-tts',
            'qwen3-tts-instruct-flash': 'qwen-tts',
            'qwen-audio-3.1-tts-flash': 'qwen-audio-tts',
            'qwen-audio-3.0-tts-plus': 'qwen-audio-tts',
            'qwen-audio-3.0-tts-flash': 'qwen-audio-tts',
            'qwen-audio-3.1-tts-plus': 'qwen-audio-tts',
            'qwen-audio-3.1-tts-next': 'qwen-audio-tts-next',
            'cosyvoice-v3-flash': 'cosyvoice',
            'cosyvoice-v2': 'cosyvoice',
            'cosyvoice-v3.5-plus': 'cosyvoice',
            'qwen3-tts-flash-realtime': 'realtime',
            'qwen-tts-realtime': 'realtime',
            'sambert-zhichu-v1': 'unsupported',
        };
        for (const [m, r] of Object.entries(tts)) expect([m, dashscopeTtsRoute(m)]).toEqual([m, r]);
    });

    it('transcribes with qwen-audio-3.1-asr-flash: input_audio with a format, 16 kHz mono', async () => {
        const f = mockFetch([jsonReply({ output: { text: '你好，阿里云。', sentence: { text: '你好，阿里云。' } }, request_id: 'r' })]);
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'qwen-audio-3.1-asr-flash' }, { ...wavReq, language: 'zh' }, f);
        expect(out).toEqual({ text: '你好，阿里云。', language: 'zh' });
        const [c] = f.calls;
        expect(c.url).toBe('https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation');
        const body = bodyJson(c);
        expect(body.model).toBe('qwen-audio-3.1-asr-flash');
        expect(body.parameters).toEqual({ format: 'wav', sample_rate: '16000', language_hints: ['zh'] });
        const item = body.input.messages[0].content[0];
        expect(item.type).toBe('input_audio');
        const sent = parseWav(Buffer.from(item.input_audio.data.replace('data:audio/wav;base64,', ''), 'base64'));
        expect([sent.sampleRate, sent.channels, sent.data.length]).toEqual([16000, 1, 32000]);
    });

    it('sends qwen-audio ASR again through temporary storage when the data URI is refused', async () => {
        const policy = {
            request_id: 'r',
            data: { policy: 'pol', signature: 'sig', upload_dir: 'dashscope-instant/x/2026-12-09/y', upload_host: 'https://dashscope-file-x.oss-cn-beijing.aliyuncs.com', expire_in_seconds: 300, oss_access_key_id: 'LTA', x_oss_object_acl: 'private', x_oss_forbid_overwrite: 'true' },
        };
        const f = mockFetch([
            jsonReply({ code: 'InvalidParameter', message: 'url error, please check url' }, 400),
            jsonReply(policy),
            new Response('', { status: 200 }),
            jsonReply({ output: { text: 'hello' } }),
        ]);
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'qwen-audio-3.0-asr-flash' }, { audio: Buffer.from('ID3mp3'), mimeType: 'audio/mpeg', fileName: 'a.mp3' }, f);
        expect(out.text).toBe('hello');
        expect(f.calls[1].url).toBe('https://dashscope.aliyuncs.com/api/v1/uploads?action=getPolicy&model=qwen-audio-3.0-asr-flash');
        const form = f.calls[2].body as FormData;
        expect(f.calls[2].url).toBe('https://dashscope-file-x.oss-cn-beijing.aliyuncs.com');
        expect(f.calls[2].headers.authorization).toBeUndefined();
        expect([...form.keys()]).toEqual(['OSSAccessKeyId', 'Signature', 'policy', 'x-oss-object-acl', 'x-oss-forbid-overwrite', 'key', 'success_action_status', 'file']);
        const key = String(form.get('key'));
        expect(key).toMatch(/^dashscope-instant\/x\/2026-12-09\/y\/alma-[0-9a-f-]+\.mp3$/);
        expect(f.calls[3].headers['x-dashscope-ossresourceresolve']).toBe('enable');
        expect(bodyJson(f.calls[3]).input.messages[0].content[0].input_audio.data).toBe(`oss://${key}`);
        expect(bodyJson(f.calls[3]).parameters).toEqual({ format: 'mp3' });
    });

    /** A Paraformer / Fun-ASR real-time server answering sentences. */
    const streamServer = (sentences: Array<Record<string, unknown>>) =>
        fakeSocketOpener((data, sock) => {
            if (typeof data !== 'string') return;
            const ev = JSON.parse(data);
            const task_id = ev.header.task_id;
            if (ev.header.action === 'run-task') sock.reply({ header: { event: 'task-started', task_id }, payload: {} });
            if (ev.header.action === 'finish-task') {
                for (const sentence of sentences) sock.reply({ header: { event: 'result-generated', task_id }, payload: { output: { sentence } } });
                sock.reply({ header: { event: 'task-finished', task_id }, payload: {} });
            }
        });

    it('transcribes with paraformer-realtime-v2 over the inference socket, format and sample rate given', async () => {
        const open = streamServer([
            { begin_time: 0, text: '今天', sentence_end: false },
            { begin_time: 0, text: '今天天气很好。', sentence_end: true },
            { begin_time: 1200, text: '出去走走。', sentence_end: true },
        ]);
        const out = await dashscopeTranscribe({ apiKey: 'sk', region: 'intl', sttModel: 'paraformer-realtime-v2' }, { ...wavReq, language: 'zh' }, mockFetch([]), { open });
        expect(out).toEqual({ text: '今天天气很好。出去走走。', language: 'zh' });
        const [{ url, headers, sock }] = open.opened;
        expect(url).toBe('wss://dashscope-intl.aliyuncs.com/api-ws/v1/inference/');
        expect(headers.Authorization).toBe('Bearer sk');
        const [run, finish] = sock.events;
        expect(run.header).toMatchObject({ action: 'run-task', streaming: 'duplex' });
        expect(run.payload).toEqual({
            task_group: 'audio',
            task: 'asr',
            function: 'recognition',
            model: 'paraformer-realtime-v2',
            parameters: { format: 'pcm', sample_rate: 16000, language_hints: ['zh'] },
            input: {},
        });
        expect(finish.header.action).toBe('finish-task');
        expect(finish.header.task_id).toBe(run.header.task_id);
        expect(Buffer.concat(sock.binary).length).toBe(32000);
        expect(sock.closed).toBe(true);
    });

    it('sends 8 kHz to an 8k model and Ogg/Opus as opus', async () => {
        const open = streamServer([{ sentence_id: 1, text: 'hello there', sentence_end: true }, { sentence_id: 2, text: 'bye', sentence_end: true }]);
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'fun-asr-flash-8k-realtime' }, wavReq, mockFetch([]), { open });
        expect(out.text).toBe('hello there bye');
        expect(open.opened[0].sock.events[0].payload.parameters).toEqual({ format: 'pcm', sample_rate: 8000 });
        expect(Buffer.concat(open.opened[0].sock.binary).length).toBe(16000);
        const ogg = Buffer.from('OggS-voice');
        await dashscopeTranscribe({ apiKey: 'k', sttModel: 'fun-asr-realtime' }, { audio: ogg, mimeType: 'audio/ogg', fileName: 'v.ogg' }, mockFetch([]), { open });
        expect(open.opened[1].sock.events[0].payload.parameters).toEqual({ format: 'opus', sample_rate: 16000 });
        expect(Buffer.concat(open.opened[1].sock.binary)).toEqual(ogg);
    });

    it('reports a failed task with its code and message', async () => {
        const open = fakeSocketOpener((data, sock) => {
            if (typeof data === 'string' && JSON.parse(data).header.action === 'run-task') {
                sock.reply({ header: { event: 'task-failed', error_code: 'InvalidParameter', error_message: 'Model not found' }, payload: {} });
            }
        });
        await expect(dashscopeTranscribe({ apiKey: 'k', sttModel: 'paraformer-realtime-v1' }, wavReq, mockFetch([]), { open })).rejects.toThrow('DashScope: InvalidParameter: Model not found');
    });

    it('reports a refused key at the handshake', async () => {
        const open = async () => {
            const sock = new (await import('./testutil')).FakeSocket(() => {});
            setImmediate(() => sock.emit('error', new Error('Unexpected server response: 401')));
            return sock;
        };
        await expect(dashscopeTranscribe({ apiKey: 'bad', sttModel: 'paraformer-realtime-v2' }, wavReq, mockFetch([]), { open })).rejects.toThrow(/HTTP 401/);
    });

    /** A realtime server: session.created on open, then script. */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any -- the JSON a test reads into
    const realtimeServer = (script: (ev: any, sock: FakeSocket) => void) =>
        fakeSocketOpener(
            (data, sock) => {
                if (typeof data === 'string') script(JSON.parse(data), sock);
            },
            sock => sock.reply({ type: 'session.created', session: { id: 's' } })
        );

    it('transcribes with qwen3-asr-flash-realtime in one manual turn', async () => {
        const open = realtimeServer((ev, sock) => {
            if (ev.type === 'session.finish') {
                sock.reply({ type: 'conversation.item.input_audio_transcription.completed', transcript: '你好。' });
                sock.reply({ type: 'session.finished' });
            }
        });
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'qwen3-asr-flash-realtime' }, { ...wavReq, language: 'zh' }, mockFetch([]), { open });
        expect(out.text).toBe('你好。');
        const [{ url, headers, sock }] = open.opened;
        expect(url).toBe('wss://dashscope.aliyuncs.com/api-ws/v1/realtime?model=qwen3-asr-flash-realtime');
        expect(headers.Authorization).toBe('Bearer k');
        const types = sock.events.map(e => e.type);
        expect(types[0]).toBe('session.update');
        expect(types.slice(-2)).toEqual(['input_audio_buffer.commit', 'session.finish']);
        expect(sock.events[0].session).toMatchObject({ input_audio_format: 'pcm', sample_rate: 16000, input_audio_transcription: { language: 'zh' }, turn_detection: null });
        const pcm = Buffer.concat(sock.events.filter(e => e.type === 'input_audio_buffer.append').map(e => Buffer.from(e.audio, 'base64')));
        expect(pcm.length).toBe(32000);
    });

    it('says which recordings a realtime model takes', async () => {
        await expect(
            dashscopeTranscribe({ apiKey: 'k', sttModel: 'qwen3-asr-flash-realtime' }, { audio: Buffer.from('OggS'), mimeType: 'audio/ogg', fileName: 'v.ogg' }, mockFetch([]), { open: realtimeServer(() => {}) })
        ).rejects.toThrow('qwen3-asr-flash-realtime takes WAV recordings, not audio/ogg; qwen3-asr-flash takes any');
    });

    const policyReply = () =>
        jsonReply({ data: { policy: 'p', signature: 's', upload_dir: 'dir', upload_host: 'https://oss.example', oss_access_key_id: 'a', x_oss_object_acl: 'private', x_oss_forbid_overwrite: 'true' } });

    it('transcribes a file model (paraformer-v2): upload, async task, poll, result file', async () => {
        const result = 'https://dashscope-result-bj.oss-cn-beijing.aliyuncs.com/r.json?Signature=s';
        const f = mockFetch([
            policyReply(),
            new Response(''),
            jsonReply({ output: { task_id: 't-1', task_status: 'PENDING' }, request_id: 'r' }),
            jsonReply({ output: { task_id: 't-1', task_status: 'RUNNING' } }),
            jsonReply({ output: { task_id: 't-1', task_status: 'SUCCEEDED', results: [{ file_url: 'oss://x', transcription_url: result, subtask_status: 'SUCCEEDED' }] } }),
            jsonReply({ file_url: 'oss://x', transcripts: [{ channel_id: 0, text: 'Hello world, this is Alma.' }] }),
        ]);
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'paraformer-v2' }, { ...wavReq, language: 'en' }, f, { sleep: noSleep });
        expect(out).toEqual({ text: 'Hello world, this is Alma.', language: 'en' });
        const submit = f.calls[2];
        expect(submit.url).toBe('https://dashscope.aliyuncs.com/api/v1/services/audio/asr/transcription');
        expect(submit.headers['x-dashscope-async']).toBe('enable');
        expect(submit.headers['x-dashscope-ossresourceresolve']).toBe('enable');
        const key = String((f.calls[1].body as FormData).get('key'));
        expect(bodyJson(submit)).toEqual({ model: 'paraformer-v2', input: { file_urls: [`oss://${key}`] }, parameters: { language_hints: ['en'] } });
        expect(f.calls[3].url).toBe('https://dashscope.aliyuncs.com/api/v1/tasks/t-1');
        expect(f.calls[5].url).toBe(result);
        expect(f.calls[5].headers.authorization).toBeUndefined();
    });

    it('sends qwen3-asr-flash-filetrans one file_url, and reads its single result', async () => {
        const f = mockFetch([
            policyReply(),
            new Response(''),
            jsonReply({ output: { task_id: 't-2', task_status: 'PENDING' } }),
            jsonReply({ output: { task_id: 't-2', task_status: 'SUCCEEDED', result: { transcription_url: 'https://r/x.json' } } }),
            jsonReply({ transcripts: [{ channel_id: 0, text: '一二三。' }] }),
        ]);
        const out = await dashscopeTranscribe({ apiKey: 'k', sttModel: 'qwen3-asr-flash-filetrans' }, wavReq, f, { sleep: noSleep });
        expect(out.text).toBe('一二三。');
        const body = bodyJson(f.calls[2]);
        expect(Object.keys(body.input)).toEqual(['file_url']);
        expect(body.input.file_url).toMatch(/^oss:\/\/dir\/alma-/);
        expect(body.parameters).toEqual({ channel_id: [0], enable_itn: false });
    });

    it('answers no text for a file with no speech, and the error of a failed task', async () => {
        const silent = mockFetch([
            policyReply(),
            new Response(''),
            jsonReply({ output: { task_id: 't', task_status: 'PENDING' } }),
            jsonReply({ output: { task_status: 'SUCCEEDED', results: [{ subtask_status: 'FAILED', code: 'SUCCESS_WITH_NO_VALID_FRAGMENT', message: 'no valid fragment' }] } }),
        ]);
        expect((await dashscopeTranscribe({ apiKey: 'k', sttModel: 'fun-asr' }, wavReq, silent, { sleep: noSleep })).text).toBe('');
        const failed = mockFetch([
            policyReply(),
            new Response(''),
            jsonReply({ output: { task_id: 't', task_status: 'PENDING' } }),
            jsonReply({ output: { task_status: 'FAILED', code: 'InvalidFile.DecodeFailed', message: 'decode failed' } }),
        ]);
        await expect(dashscopeTranscribe({ apiKey: 'k', sttModel: 'fun-asr' }, wavReq, failed, { sleep: noSleep })).rejects.toThrow('DashScope: InvalidFile.DecodeFailed: decode failed');
    });

    /** A CosyVoice server answering PCM in two frames. */
    const cosyServer = () =>
        fakeSocketOpener((data, sock) => {
            if (typeof data !== 'string') return;
            const ev = JSON.parse(data);
            if (ev.header.action === 'run-task') sock.reply({ header: { event: 'task-started', task_id: ev.header.task_id }, payload: {} });
            if (ev.header.action === 'finish-task') {
                sock.audio(Buffer.alloc(480));
                sock.audio(Buffer.alloc(320));
                sock.reply({ header: { event: 'task-finished', task_id: ev.header.task_id }, payload: {} });
            }
        });

    it('speaks with cosyvoice-v3-flash over the inference socket, in its own voice instead of Cherry', async () => {
        const open = cosyServer();
        const out = await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v3-flash', ttsVoice: 'Cherry' }, '你好', mockFetch([]), { open });
        const w = parseWav(out);
        expect([w.sampleRate, w.channels, w.data.length]).toEqual([24000, 1, 800]);
        const [run, cont, finish] = open.opened[0].sock.events;
        expect(open.opened[0].url).toBe('wss://dashscope.aliyuncs.com/api-ws/v1/inference/');
        expect(run.payload).toMatchObject({ task: 'tts', function: 'SpeechSynthesizer', model: 'cosyvoice-v3-flash', parameters: { text_type: 'PlainText', voice: 'longanyang', format: 'pcm', sample_rate: 24000 } });
        expect(cont).toMatchObject({ header: { action: 'continue-task' }, payload: { input: { text: '你好' } } });
        expect(finish.header.action).toBe('finish-task');
        // A voice of its own is kept.
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v2', ttsVoice: 'longxiaochun_v2' }, 'x', mockFetch([]), { open });
        expect(open.opened[1].sock.events[0].payload.parameters.voice).toBe('longxiaochun_v2');
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v2' }, 'x', mockFetch([]), { open });
        expect(open.opened[2].sock.events[0].payload.parameters.voice).toBe('longxiaochun_v2');
    });

    it('asks for a voice where the model has no default', async () => {
        await expect(dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v9-flash' }, 'x', mockFetch([]), { open: cosyServer() })).rejects.toThrow(
            'cosyvoice-v9-flash has no default voice: set Voice to one of its voice ids'
        );
    });

    // X: @gpt666666 — CosyVoice v3.5 has no system voices at all: only a
    // designed or cloned one, made for that model.
    it('says cosyvoice-v3.5-plus needs a designed or cloned voice, and speaks with one', async () => {
        await expect(dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v3.5-plus' }, 'x', mockFetch([]), { open: cosyServer() })).rejects.toThrow(
            'cosyvoice-v3.5-plus has no system voices: create one with voice design or cloning'
        );
        const open = cosyServer();
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'cosyvoice-v3.5-plus', ttsVoice: 'cosyvoice-v3.5-plus-vd-abc123' }, '你好', mockFetch([]), { open });
        expect(open.opened[0].sock.events[0].payload).toMatchObject({ model: 'cosyvoice-v3.5-plus', parameters: { voice: 'cosyvoice-v3.5-plus-vd-abc123' } });
    });

    // X: @gpt666666 — each Qwen-Audio-TTS model in the report reaches
    // SpeechSynthesizer with a voice of its own generation.
    it('gives each Qwen-Audio-TTS model its own default voice', async () => {
        const voices: Record<string, string> = {
            'qwen-audio-3.1-tts-plus': 'longanhuan_v3.1',
            'qwen-audio-3.1-tts-flash': 'longanhuan_v3.1',
            'qwen-audio-3.0-tts-flash': 'longanhuan_v3.6',
            'qwen-audio-3.0-tts-plus': 'longanhuan_v3.6',
        };
        for (const [model, voice] of Object.entries(voices)) {
            const f = mockFetch([jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }), new Response(new Uint8Array(wavFixture(2)))]);
            await dashscopeSynthesize({ apiKey: 'k', ttsModel: model, ttsVoice: 'Cherry' }, '你好', f);
            expect(f.calls[0].url).toBe('https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer');
            expect([model, bodyJson(f.calls[0]).input]).toEqual([model, { text: '你好', voice, format: 'wav', sample_rate: 24000 }]);
        }
    });

    it('passes a speaking style to Qwen-Audio-TTS as input.instruction', async () => {
        const f = mockFetch([jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }), new Response(new Uint8Array(wavFixture(2)))]);
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen-audio-3.1-tts-plus', ttsInstructions: ' 温柔，慢一点 ' }, '晚安', f);
        expect(bodyJson(f.calls[0]).input).toEqual({ text: '晚安', voice: 'longanhuan_v3.1', format: 'wav', sample_rate: 24000, instruction: '温柔，慢一点' });
    });

    // X: @gpt666666 — 3.1-tts-next takes no text and no voice id: one
    // text_prompt that says who speaks, how, and quotes the lines.
    it('speaks with qwen-audio-3.1-tts-next through a text_prompt', async () => {
        const f = mockFetch([
            jsonReply({ output: { audio: { url: 'https://oss/a.wav', duration: 1 } } }),
            new Response(new Uint8Array(wavFixture(4))),
            jsonReply({ output: { audio: { url: 'https://oss/b.wav' } } }),
            new Response(new Uint8Array(wavFixture(4))),
        ]);
        const out = await dashscopeSynthesize({ apiKey: 'k', region: 'intl', ttsModel: 'qwen-audio-3.1-tts-next', ttsVoice: 'Cherry', ttsInstructions: '一位年轻男性兴奋地喊道' }, '我们赢了！', f);
        expect(parseWav(out).data.length).toBe(8);
        expect(f.calls[0].url).toBe('https://dashscope-intl.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer');
        expect(bodyJson(f.calls[0])).toEqual({
            model: 'qwen-audio-3.1-tts-next',
            input: { text_prompt: '一位年轻男性兴奋地喊道：“我们赢了！”', format: 'wav', sample_rate: 24000, channels: 1 },
        });
        // No style: a plain, clear voice.
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen-audio-3.1-tts-next' }, 'Good night.', f);
        expect(bodyJson(f.calls[2]).input.text_prompt).toBe('A woman says, in a natural, clear voice: "Good night."');
    });

    it('writes the text_prompt in the language of the lines', () => {
        expect(dashscopeTextPrompt('你好', undefined)).toBe('一位女性用自然、清晰的语气说：“你好”');
        expect(dashscopeTextPrompt('こんにちは', 'A calm old man says.')).toBe('A calm old man says：“こんにちは”');
        expect(dashscopeTextPrompt('Hi', 'An excited child shouts:')).toBe('An excited child shouts: "Hi"');
    });

    it('knows which read-aloud models take a style', () => {
        for (const m of ['qwen-audio-3.1-tts-next', 'qwen-audio-3.1-tts-plus', 'qwen-audio-3.0-tts-flash', 'qwen3-tts-instruct-flash', 'qwen3-tts-instruct-flash-realtime']) {
            expect([m, dashscopeTtsTakesInstructions(m)]).toEqual([m, true]);
        }
        for (const m of ['qwen3-tts-flash', 'qwen3-tts-flash-realtime', 'cosyvoice-v3-flash', 'cosyvoice-v3.5-plus', 'qwen-audio-3.1-asr-flash', 'qwen-tts']) {
            expect([m, dashscopeTtsTakesInstructions(m)]).toEqual([m, false]);
        }
    });

    it('passes Qwen3-TTS-Instruct its instructions, and no style to a model without one', async () => {
        const reply = () => [jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }), new Response(new Uint8Array(wavFixture(2)))];
        const f = mockFetch([...reply(), ...reply()]);
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen3-tts-instruct-flash', ttsInstructions: 'Fast, rising intonation' }, 'Hi', f);
        expect(bodyJson(f.calls[0])).toEqual({ model: 'qwen3-tts-instruct-flash', input: { text: 'Hi', voice: 'Cherry' }, parameters: { instructions: 'Fast, rising intonation' } });
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen3-tts-flash', ttsInstructions: 'Fast' }, 'Hi', f);
        expect(bodyJson(f.calls[2])).toEqual({ model: 'qwen3-tts-flash', input: { text: 'Hi', voice: 'Cherry' } });
    });

    it('speaks with qwen-audio-3.1-tts-flash through SpeechSynthesizer, format and rate given', async () => {
        const f = mockFetch([jsonReply({ output: { audio: { url: 'https://oss/x.wav' } } }), new Response(new Uint8Array(wavFixture(6)))]);
        const out = await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen-audio-3.1-tts-flash' }, 'Hello', f);
        expect(f.calls[0].url).toBe('https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer');
        expect(bodyJson(f.calls[0])).toEqual({ model: 'qwen-audio-3.1-tts-flash', input: { text: 'Hello', voice: 'longanhuan_v3.1', format: 'wav', sample_rate: 24000 } });
        expect(parseWav(out).data.length).toBe(12);
    });

    it('speaks with qwen3-tts-flash-realtime in commit mode', async () => {
        const open = realtimeServer((ev, sock) => {
            if (ev.type === 'input_text_buffer.commit') {
                sock.reply({ type: 'response.audio.delta', delta: Buffer.alloc(100).toString('base64') });
                sock.reply({ type: 'response.audio.delta', delta: Buffer.alloc(60).toString('base64') });
                sock.reply({ type: 'response.done' });
            }
            if (ev.type === 'session.finish') sock.reply({ type: 'session.finished' });
        });
        const out = await dashscopeSynthesize({ apiKey: 'k', region: 'intl', ttsModel: 'qwen3-tts-flash-realtime' }, 'Hi', mockFetch([]), { open });
        expect(parseWav(out).data.length).toBe(160);
        const [{ url, sock }] = open.opened;
        expect(url).toBe('wss://dashscope-intl.aliyuncs.com/api-ws/v1/realtime?model=qwen3-tts-flash-realtime');
        expect(sock.events.map(e => e.type)).toEqual(['session.update', 'input_text_buffer.append', 'input_text_buffer.commit', 'session.finish']);
        expect(sock.events[0].session).toEqual({ mode: 'commit', voice: 'Cherry', response_format: 'pcm', sample_rate: 24000 });
        expect(sock.events[1].text).toBe('Hi');
    });

    it('sends the realtime instruct model its instructions in session.update', async () => {
        const open = realtimeServer((ev, sock) => {
            if (ev.type === 'input_text_buffer.commit') {
                sock.reply({ type: 'response.audio.delta', delta: Buffer.alloc(10).toString('base64') });
                sock.reply({ type: 'response.done' });
            }
            if (ev.type === 'session.finish') sock.reply({ type: 'session.finished' });
        });
        await dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen3-tts-instruct-flash-realtime', ttsInstructions: '语速较快' }, '你好', mockFetch([]), { open });
        expect(open.opened[0].url).toBe('wss://dashscope.aliyuncs.com/api-ws/v1/realtime?model=qwen3-tts-instruct-flash-realtime');
        expect(open.opened[0].sock.events[0].session).toEqual({ mode: 'commit', voice: 'Cherry', response_format: 'pcm', sample_rate: 24000, instructions: '语速较快' });
    });

    it('surfaces a realtime error', async () => {
        const open = realtimeServer((ev, sock) => {
            if (ev.type === 'session.update') sock.reply({ type: 'error', error: { code: 'InvalidParameter', message: 'voice not found' } });
        });
        await expect(dashscopeSynthesize({ apiKey: 'k', ttsModel: 'qwen-tts-realtime', ttsVoice: 'Nope' }, 'Hi', mockFetch([]), { open })).rejects.toThrow('DashScope: InvalidParameter: voice not found');
    });

    it('names the models to use instead of one it cannot speak with', async () => {
        await expect(dashscopeSynthesize({ apiKey: 'k', ttsModel: 'sambert-zhichu-v1' }, 'x', mockFetch([]))).rejects.toThrow(
            'sambert-zhichu-v1 is not supported: use qwen3-tts-flash, cosyvoice-v3-flash or qwen-audio-3.1-tts-flash'
        );
    });
});
