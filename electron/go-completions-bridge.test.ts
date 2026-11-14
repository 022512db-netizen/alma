import { describe, expect, it, vi } from 'vitest';
import {
    type CompletionPrepareHost,
    completionMessagesAreText,
    completionModelMessagesAreText,
    prepareChatCompletion,
    registerGoCompletionsBridge,
} from './go-completions-bridge';

const providers: Record<string, Record<string, any>> = {
    c: { id: 'c', type: 'custom', enabled: true, baseURL: 'http://x', models: ['m'], customHeaders: 'secret' },
    a: { id: 'a', type: 'anthropic', enabled: true, models: [{ id: 'm' }] },
    o: { id: 'o', type: 'openai', enabled: true, models: [] },
    g: { id: 'g', type: 'google', enabled: true, models: ['m'] },
    off: { id: 'off', type: 'custom', enabled: false, baseURL: 'http://x' },
    nob: { id: 'nob', type: 'custom', enabled: true },
};

function host(over: Partial<CompletionPrepareHost> = {}): CompletionPrepareHost & { warns: string[] } {
    const warns: string[] = [];
    return {
        warns,
        parseModelString: (m: string) => {
            const i = m.indexOf(':');
            return i > 0 ? { providerId: m.slice(0, i), modelId: m.slice(i + 1) } : null;
        },
        isPluginProvider: id => id === 'plug',
        getProvider: id => providers[id],
        providerBlocker: p => (p.type === 'custom' && !p.baseURL ? 'custom-no-base-url' : null),
        convertMessages: async messages =>
            (messages as any[]).map(m => ({ role: m.role, content: m.parts.map((p: any) => ({ type: 'text', text: p.text })) })),
        warn: m => warns.push(m),
        persistHostedImage: () => 'file:///cache/x.png',
        ...over,
    };
}

const text = [{ role: 'user', parts: [{ type: 'text', text: 'hi' }] }];

describe('prepareChatCompletion (go-bridge(completions) B23)', () => {
    it('hands Go a text-only request on custom / openai / anthropic', async () => {
        const h = host();
        const r = await prepareChatCompletion({ model: 'c:m', messages: text }, h);
        expect(r).toEqual({
            kind: 'go',
            stream: true,
            providerId: 'c',
            modelId: 'm',
            provider: { id: 'c', type: 'custom', enabled: true, baseURL: 'http://x', hasCustomHeaders: true },
            modelMessages: [{ role: 'user', content: [{ type: 'text', text: 'hi' }] }],
        });
        expect(h.warns).toEqual([]);
        expect(await prepareChatCompletion({ model: 'a:m', messages: text, stream: false }, h)).toMatchObject({ kind: 'go', stream: false });
        // Not in the enabled list: chatCompletions' warning, once.
        expect(await prepareChatCompletion({ model: 'o:x', messages: text }, h)).toMatchObject({ kind: 'go', providerId: 'o' });
        expect(h.warns).toEqual(['[REST] Model "x" is not in the enabled list for provider "o". Proceeding anyway.']);
    });

    it.each([
        ['no messages', { model: 'c:m' }, 'validation'],
        ['messages not an array', { model: 'c:m', messages: 'x' }, 'validation'],
        ['no model', { messages: text }, 'validation'],
        ['bad model', { model: 'cm', messages: text }, 'validation'],
        ['tools', { model: 'c:m', messages: text, tools: ['Bash'] }, 'tools'],
        ['plugin provider', { model: 'plug:m', messages: text }, 'plugin-provider'],
        ['unknown provider', { model: 'zz:m', messages: text }, 'provider-unavailable'],
        ['disabled provider', { model: 'off:m', messages: text }, 'provider-unavailable'],
        ['other provider type', { model: 'g:m', messages: text }, 'provider-type:google'],
        ['provider blocker', { model: 'nob:m', messages: text }, 'custom-no-base-url'],
        ['gemini', { model: 'c:Gemini-2.5', messages: text }, 'gemini'],
        ['file part', { model: 'c:m', messages: [{ role: 'user', parts: [{ type: 'file', url: 'data:x' }] }] }, 'non-text'],
        ['no parts', { model: 'c:m', messages: [{ role: 'user', content: 'hi' }] }, 'non-text'],
        ['tool role', { model: 'c:m', messages: [{ role: 'tool', parts: [] }] }, 'non-text'],
    ])('keeps %s in Node', async (_name, body, reason) => {
        expect(await prepareChatCompletion(body, host())).toEqual({ kind: 'node', reason });
    });

    it('an empty tools array is no tools (resolveToolSelection → undefined)', async () => {
        expect(await prepareChatCompletion({ model: 'c:m', messages: text, tools: [] }, host())).toMatchObject({ kind: 'go' });
    });

    it('a failing or non-text conversion stays in Node', async () => {
        const spy = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const boom = host({
            convertMessages: async () => {
                throw new Error('boom');
            },
        });
        expect(await prepareChatCompletion({ model: 'c:m', messages: text }, boom)).toEqual({ kind: 'node', reason: 'prepare-error' });
        spy.mockRestore();
        const file = host({ convertMessages: async () => [{ role: 'user', content: [{ type: 'file', data: 'x', mediaType: 'a/b' }] }] });
        expect(await prepareChatCompletion({ model: 'c:m', messages: text }, file)).toEqual({ kind: 'node', reason: 'non-text-model-messages' });
    });

    it('text checks', () => {
        expect(completionMessagesAreText([{ role: 'assistant', parts: [{ type: 'text', text: '' }] }])).toBe(true);
        expect(completionMessagesAreText([{ role: 'user', parts: [{ type: 'reasoning', text: 'x' }] }])).toBe(false);
        expect(completionMessagesAreText([{ role: 'user', content: 'x', parts: [] }])).toBe(false);
        expect(completionModelMessagesAreText([{ role: 'system', content: 's' }])).toBe(true);
        expect(completionModelMessagesAreText([{ role: 'tool', content: [] }])).toBe(false);
    });
});

describe('registerGoCompletionsBridge', () => {
    function mount() {
        const routes: Record<string, (req: any, res: any) => unknown> = {};
        registerGoCompletionsBridge({ post: (p, h) => (routes[p] = h) }, host(), req => req.headers.ok === '1');
        const call = async (path: string, body: unknown, ok = '1') => {
            const out: { status?: number; body?: unknown } = {};
            const res = {
                status(s: number) {
                    out.status = s;
                    return res;
                },
                json(b: unknown) {
                    out.body = b;
                },
                end() {},
            };
            await routes[path]({ headers: { ok }, body }, res);
            return out;
        };
        return call;
    }

    it('checks the bridge secret and answers prepare / persist-image', async () => {
        const call = mount();
        expect((await call('/__alma_go/completions/prepare', {}, '0')).status).toBe(403);
        expect(await call('/__alma_go/completions/prepare', { model: 'c:m' })).toEqual({ status: 200, body: { kind: 'node', reason: 'validation' } });
        expect(await call('/__alma_go/completions/persist-image', { base64: 'AA', mediaType: 'image/png' })).toEqual({
            status: 200,
            body: { url: 'file:///cache/x.png' },
        });
        expect((await call('/__alma_go/completions/persist-image', { base64: 1 })).status).toBe(400);
    });
});
