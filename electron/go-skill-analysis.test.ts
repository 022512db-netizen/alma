import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterEach, describe, expect, it } from 'vitest';
import { goSkillAnalysisOn, runSkillAnalysisInGo, useGoSkillAnalysis } from './go-skill-analysis';

const req = { message: 'hi', skills: [{ id: 'a:b', name: 'B', description: 'Bee' }], context: [{ role: 'user' as const, text: 'before' }], model: 'p:m' };

async function fakeGo(lines: unknown[]) {
    let got: any;
    const server = http.createServer((rq, rs) => {
        let body = '';
        rq.on('data', c => (body += c));
        rq.on('end', () => {
            expect(rq.url).toBe('/__alma_go/skill-analysis');
            expect(rq.headers['x-alma-go-secret']).toBe('sec');
            got = JSON.parse(body);
            rs.writeHead(200, { 'Content-Type': 'application/x-ndjson' });
            for (const l of lines) rs.write(JSON.stringify(l) + '\n');
            rs.end();
        });
    });
    await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
    useGoSkillAnalysis(`http://127.0.0.1:${(server.address() as AddressInfo).port}`, 'sec');
    return { body: () => got, close: () => new Promise<void>(r => server.close(() => r())) };
}

afterEach(() => useGoSkillAnalysis('', ''));

describe('go-skill-analysis', () => {
    it('is off without a server', async () => {
        expect(goSkillAnalysisOn()).toBe(false);
        expect(await runSkillAnalysisInGo(req)).toBeNull();
    });

    it('reports the stages and returns the result', async () => {
        const result = { skillIds: ['a:b'], reasoning: 'r' };
        const go = await fakeGo([
            { type: 'progress', stage: 'analyzing', message: 'Analyzing your request for relevant skills...' },
            { type: 'progress', stage: 'ready', message: 'Selected 1 skill', selectedSkills: ['a:b'] },
            { type: 'result', result },
        ]);
        const stages: unknown[] = [];
        try {
            expect(await runSkillAnalysisInGo(req, p => stages.push(p))).toEqual(result);
            expect(go.body()).toEqual(req);
            expect(stages).toEqual([
                { stage: 'analyzing', message: 'Analyzing your request for relevant skills...' },
                { stage: 'ready', message: 'Selected 1 skill', selectedSkills: ['a:b'] },
            ]);
        } finally {
            await go.close();
        }
    });

    it('hands a fallback back', async () => {
        const go = await fakeGo([{ type: 'fallback', reason: 'toolgen: node' }]);
        try {
            expect(await runSkillAnalysisInGo(req)).toBeNull();
        } finally {
            await go.close();
        }
    });

    it('throws when the stream ends without a result', async () => {
        const go = await fakeGo([{ type: 'progress', stage: 'analyzing', message: 'x' }]);
        try {
            await expect(runSkillAnalysisInGo(req)).rejects.toThrow(/without a result/);
        } finally {
            await go.close();
        }
    });
});
