import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterEach, describe, expect, it } from 'vitest';
import { generateSlugInGo, useGoSlug } from './go-slug';
import { runInLlmSession } from './llm-session';

async function fakeGo(status: number, answer: unknown) {
    let got: any;
    const server = http.createServer((rq, rs) => {
        let body = '';
        rq.on('data', c => (body += c));
        rq.on('end', () => {
            expect(rq.url).toBe('/__alma_go/turn/slug');
            expect(rq.headers['x-alma-go-secret']).toBe('sec');
            got = JSON.parse(body);
            rs.writeHead(status, { 'Content-Type': 'application/json' });
            rs.end(JSON.stringify(answer));
        });
    });
    await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
    useGoSlug(`http://127.0.0.1:${(server.address() as AddressInfo).port}`, 'sec');
    return { body: () => got, close: () => new Promise<void>(r => server.close(() => r())) };
}

afterEach(() => useGoSlug('', ''));

describe('go-slug (turn begin S1)', () => {
    it('is off without a server', async () => {
        expect(await generateSlugInGo('hi')).toBeUndefined();
    });

    it("returns Go's slug, and Go's null", async () => {
        for (const slug of ['fix-login-bug', null]) {
            const go = await fakeGo(200, { slug });
            try {
                expect(await generateSlugInGo('fix the login bug')).toBe(slug);
                expect(go.body()).toEqual({ text: 'fix the login bug' });
            } finally {
                await go.close();
            }
        }
    });

    it("names the turn's chat as sessionId", async () => {
        const go = await fakeGo(200, { slug: 'a-b' });
        try {
            expect(await runInLlmSession('thread-1', () => generateSlugInGo('a b'))).toBe('a-b');
            expect(go.body()).toEqual({ text: 'a b', sessionId: 'thread-1' });
        } finally {
            await go.close();
        }
    });

    it('hands a fallback, a bad answer or a failed call back to the caller', async () => {
        for (const [status, answer] of [
            [200, { fallback: 'unported' }],
            [200, {}],
            [500, { error: 'x' }],
        ] as const) {
            const go = await fakeGo(status, answer);
            try {
                expect(await generateSlugInGo('x')).toBeUndefined();
            } finally {
                await go.close();
            }
        }
    });
});
