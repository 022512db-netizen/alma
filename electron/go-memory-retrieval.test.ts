import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterEach, describe, expect, it } from 'vitest';
import { goMemoryRetrievalOn, retrieveMemoriesInGo, useGoMemoryRetrieval } from './go-memory-retrieval';

const req = { message: 'hi', threadId: 't1', userId: 'telegram:1', toolModel: 'p:m' };

async function fakeGo(lines: unknown[]) {
    let got: any;
    const server = http.createServer((rq, rs) => {
        let body = '';
        rq.on('data', c => (body += c));
        rq.on('end', () => {
            expect(rq.url).toBe('/__alma_go/memory-retrieval');
            expect(rq.headers['x-alma-go-secret']).toBe('sec');
            got = JSON.parse(body);
            rs.writeHead(200, { 'Content-Type': 'application/x-ndjson' });
            for (const l of lines) rs.write(JSON.stringify(l) + '\n');
            rs.end();
        });
    });
    await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
    useGoMemoryRetrieval(`http://127.0.0.1:${(server.address() as AddressInfo).port}`, 'sec');
    return { body: () => got, close: () => new Promise<void>(r => server.close(() => r())) };
}

afterEach(() => useGoMemoryRetrieval('', ''));

describe('go-memory-retrieval', () => {
    it('is off without a server', async () => {
        expect(goMemoryRetrievalOn()).toBe(false);
        expect(await retrieveMemoriesInGo(req)).toBeNull();
    });

    it('reports the stages and returns the result', async () => {
        const used = [{ id: 'm1', content: 'User likes tea' }];
        const result = { context: '## Relevant Memories\n1. User likes tea', usedMemories: used };
        const go = await fakeGo([
            { type: 'progress', stage: 'retrieving', message: 'Retrieving memories...' },
            { type: 'progress', stage: 'ready', message: 'Memories retrieved', retrievedMemories: used },
            { type: 'result', result },
        ]);
        const stages: unknown[] = [];
        try {
            expect(await retrieveMemoriesInGo(req, p => stages.push(p))).toEqual(result);
            expect(go.body()).toEqual(req);
            expect(stages).toEqual([
                { stage: 'retrieving', message: 'Retrieving memories...' },
                { stage: 'ready', message: 'Memories retrieved', retrievedMemories: used },
            ]);
        } finally {
            await go.close();
        }
    });

    it('passes on why memory found nothing: no embedding model, or the embedding error (X: Xezn_w)', async () => {
        const empty = { context: '', usedMemories: [] };
        const go = await fakeGo([
            { type: 'progress', stage: 'ready', message: 'No embedding model', retrievedMemories: [], noEmbeddingModel: true },
            { type: 'progress', stage: 'ready', message: 'Memory retrieval failed', retrievedMemories: [], error: 'model not found' },
            { type: 'result', result: empty },
        ]);
        const stages: unknown[] = [];
        try {
            expect(await retrieveMemoriesInGo(req, p => stages.push(p))).toEqual(empty);
            expect(stages).toEqual([
                { stage: 'ready', message: 'No embedding model', retrievedMemories: [], noEmbeddingModel: true },
                { stage: 'ready', message: 'Memory retrieval failed', retrievedMemories: [], error: 'model not found' },
            ]);
        } finally {
            await go.close();
        }
    });

    it('hands a fallback back', async () => {
        const go = await fakeGo([{ type: 'fallback', reason: 'defer' }]);
        try {
            expect(await retrieveMemoriesInGo(req)).toBeNull();
        } finally {
            await go.close();
        }
    });

    it('throws when the stream ends without a result', async () => {
        const go = await fakeGo([{ type: 'progress', stage: 'retrieving', message: 'x' }]);
        try {
            await expect(retrieveMemoriesInGo(req)).rejects.toThrow(/without a result/);
        } finally {
            await go.close();
        }
    });
});
