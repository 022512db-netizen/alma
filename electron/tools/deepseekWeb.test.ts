import { beforeEach, describe, expect, it, vi } from 'vitest';

const fetchMock = vi.fn();
vi.mock('../network', () => ({ networkFetch: (...args: unknown[]) => fetchMock(...args) }));
vi.mock('../database-sqlite', () => ({ databaseService: { getAllProviders: () => [], getSettings: () => null } }));

const { deepSeekWebBase, deepSeekWebConfigFrom, deepSeekSearch, deepSeekFetch, DeepSeekWebError } = await import('./deepseekWeb');

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const cfg = { apiKey: 'sk-test', base: 'https://api.deepseek.com' };

describe('deepseekWeb', () => {
    beforeEach(() => fetchMock.mockReset());

    it('takes the address the provider uses, without the API path', () => {
        expect(deepSeekWebBase(undefined)).toBe('https://api.deepseek.com');
        expect(deepSeekWebBase('https://api.deepseek.com/v1/')).toBe('https://api.deepseek.com');
        expect(deepSeekWebBase('https://api.deepseek.com/anthropic')).toBe('https://api.deepseek.com');
        expect(deepSeekWebBase('https://proxy.example.com/deepseek')).toBe('https://proxy.example.com/deepseek');
    });

    it('uses the first enabled DeepSeek provider with a key', () => {
        expect(deepSeekWebConfigFrom([{ type: 'openai', apiKey: 'a' }])).toBeNull();
        expect(
            deepSeekWebConfigFrom([
                { type: 'deepseek', enabled: false, apiKey: 'off' },
                { type: 'deepseek', enabled: true, apiKey: '' },
                { type: 'deepseek', enabled: true, apiKey: 'sk-1,sk-2', baseURL: 'https://ds.example.com/v1' },
            ])
        ).toEqual({ apiKey: 'sk-1', base: 'https://ds.example.com' });
    });

    it('searches with the key and maps the results', async () => {
        fetchMock.mockResolvedValue(
            json(200, {
                results: [
                    { title: 'A', url: 'https://a.example/x', snippet: 's', summary: 'sum', content: '', date: null },
                    { title: 'no url' },
                ],
            })
        );
        const results = await deepSeekSearch(cfg, 'q'.repeat(200), 80, false);
        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe('https://api.deepseek.com/v1/tools/search');
        expect(init.headers.Authorization).toBe('Bearer sk-test');
        const body = JSON.parse(init.body);
        expect(body.query).toHaveLength(128);
        expect(body.count).toBe(50);
        expect(body.need_content).toBe(false);
        expect(results).toEqual([{ title: 'A', url: 'https://a.example/x', snippet: 's', summary: 'sum', content: undefined, date: undefined }]);
    });

    it('says what to do when DeepSeek refuses', async () => {
        fetchMock.mockResolvedValue(json(402, { error: { message: 'Insufficient Balance' } }));
        await expect(deepSeekSearch(cfg, 'q', 5, false)).rejects.toThrow(/insufficient balance \(402\)/);
        fetchMock.mockResolvedValue(json(401, { error: { message: 'Authentication Fails' } }));
        await expect(deepSeekSearch(cfg, 'q', 5, false)).rejects.toThrow(/key was rejected \(401\).*Settings → Providers/);
        fetchMock.mockResolvedValue(new Response('Not Found', { status: 404 }));
        await expect(deepSeekSearch({ ...cfg, base: 'https://proxy.example.com' }, 'q', 5, false)).rejects.toThrow(
            /proxy\.example\.com has no Search API \(404\)/
        );
    });

    it('fetches a page as Markdown and treats an empty page as a failure', async () => {
        fetchMock.mockResolvedValue(json(200, { title: 'T', content: '# T\n\nbody' }));
        expect(await deepSeekFetch(cfg, 'https://a.example/')).toEqual({ title: 'T', content: '# T\n\nbody' });
        expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ url: 'https://a.example/' });
        fetchMock.mockResolvedValue(json(200, { title: '', content: '  ' }));
        await expect(deepSeekFetch(cfg, 'https://a.example/')).rejects.toBeInstanceOf(DeepSeekWebError);
    });
});
