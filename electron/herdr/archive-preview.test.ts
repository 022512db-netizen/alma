import express from 'express';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { registerHerdrRoutes } from './index';
import { claudeProjectDir } from './past-sessions';

async function getJson(base: string, urlPath: string): Promise<{ status: number; body: any }> {
    const res = await fetch(base + urlPath);
    const body = await res.json();
    return { status: res.status, body };
}

describe('Herdr archived chat read-only preview routes', () => {
    const cleanups: (() => Promise<void> | void)[] = [];
    const origHome = process.env.HOME;
    const origClaudeDir = process.env.CLAUDE_CONFIG_DIR;
    const origGoHerdr = process.env.ALMA_GO_HERDR;

    afterEach(async () => {
        while (cleanups.length) {
            await cleanups.pop()?.();
        }
        if (origHome === undefined) delete process.env.HOME;
        else process.env.HOME = origHome;
        if (origClaudeDir === undefined) delete process.env.CLAUDE_CONFIG_DIR;
        else process.env.CLAUDE_CONFIG_DIR = origClaudeDir;
        if (origGoHerdr === undefined) delete process.env.ALMA_GO_HERDR;
        else process.env.ALMA_GO_HERDR = origGoHerdr;
    });

    it('reads archived Claude transcripts and subagents read-only without changing archive state', async () => {
        const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-arch-preview-'));
        cleanups.push(() => fs.rmSync(tmp, { recursive: true, force: true }));
        const dataDir = path.join(tmp, 'data');
        const claudeConfig = path.join(tmp, 'claude');
        const workdir = path.join(tmp, 'repo');
        fs.mkdirSync(dataDir, { recursive: true });
        fs.mkdirSync(workdir, { recursive: true });

        const sid = '11111111-1111-4111-8111-111111111111';
        const projDir = path.join(claudeConfig, 'projects', claudeProjectDir(workdir));
        fs.mkdirSync(projDir, { recursive: true });
        const transcriptPath = path.join(projDir, `${sid}.jsonl`);
        fs.writeFileSync(
            transcriptPath,
            [
                JSON.stringify({ type: 'user', uuid: 'u1', timestamp: '2026-12-01T10:00:00Z', cwd: workdir, message: { role: 'user', content: 'Audit the retry policy' } }),
                JSON.stringify({
                    type: 'assistant',
                    uuid: 'a1',
                    timestamp: '2026-12-01T10:00:04Z',
                    message: { role: 'assistant', content: [{ type: 'tool_use', id: 'toolu_1', name: 'Read', input: { file_path: path.join(workdir, 'retry.ts') } }] },
                }),
                JSON.stringify({
                    type: 'user',
                    uuid: 'u2',
                    timestamp: '2026-12-01T10:00:05Z',
                    message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'export const MAX_RETRY = 3;' }] },
                }),
                JSON.stringify({
                    type: 'assistant',
                    uuid: 'a2',
                    timestamp: '2026-12-01T10:00:09Z',
                    message: { role: 'assistant', content: [{ type: 'text', text: 'Conclusion: exponential backoff is bounded cleanly.' }] },
                }),
            ].join('\n') + '\n'
        );

        const subDir = path.join(projDir, sid, 'subagents');
        fs.mkdirSync(subDir, { recursive: true });
        fs.writeFileSync(path.join(subDir, 'agent-s1.meta.json'), JSON.stringify({ toolUseId: 'toolu_sub', agentType: 'Explore', description: 'Check callers', finished: true }));
        fs.writeFileSync(
            path.join(subDir, 'agent-s1.jsonl'),
            [
                JSON.stringify({ type: 'user', uuid: 'su1', isSidechain: true, timestamp: '2026-12-01T10:00:02Z', message: { role: 'user', content: 'Find callers' } }),
                JSON.stringify({ type: 'assistant', uuid: 'sa1', isSidechain: true, timestamp: '2026-12-01T10:00:03Z', message: { role: 'assistant', content: [{ type: 'text', text: '2 callers found.' }] } }),
            ].join('\n') + '\n'
        );

        // Seed archived-tabs.json directly with one valid chat and one missing transcript chat.
        fs.writeFileSync(
            path.join(dataDir, 'archived-tabs.json'),
            JSON.stringify({
                chats: [
                    {
                        id: 'arch-1',
                        archived_at: Date.now() - 60_000,
                        reason: 'manual',
                        workspace_id: 'w1',
                        workspace: 'repo',
                        folder: workdir,
                        tab: 'retry audit',
                        title: 'Audit retry policy',
                        agent: 'claude',
                        session: sid,
                        cwd: workdir,
                        args: [],
                        last_active_at: Date.now() - 60_000,
                    },
                    {
                        id: 'arch-missing',
                        archived_at: Date.now() - 120_000,
                        reason: 'manual',
                        workspace_id: 'w1',
                        workspace: 'repo',
                        folder: workdir,
                        tab: 'gone',
                        title: 'Deleted transcript',
                        agent: 'claude',
                        session: '99999999-9999-4999-8999-999999999999',
                        cwd: workdir,
                        args: [],
                        last_active_at: null,
                    },
                ],
            })
        );

        delete process.env.ALMA_GO_HERDR;
        process.env.CLAUDE_CONFIG_DIR = claudeConfig;

        const app = express();
        app.use(express.json());
        registerHerdrRoutes(app, { dataDir, agentSkills: () => false });

        const server = http.createServer(app);
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', () => resolve()));
        cleanups.push(() => new Promise<void>(resolve => server.close(() => resolve())));
        const addr = server.address();
        if (!addr || typeof addr === 'string') throw new Error('no port');
        const base = `http://127.0.0.1:${addr.port}`;

        const miss = await getJson(base, '/api/herdr/archive/chat?id=unknown');
        expect(miss.status).toBe(404);
        expect(miss.body.error.code).toBe('not_found');

        const full = await getJson(base, '/api/herdr/archive/chat?id=arch-1&limit=60');
        expect(full.status).toBe(200);
        expect(full.body.session_id).toBe(sid);
        expect(full.body.page.items).toHaveLength(3);
        expect(full.body.page.items[0].kind).toBe('user');
        expect(full.body.page.items[0].text).toContain('Audit the retry policy');
        expect(full.body.page.items[1].kind).toBe('tool');
        expect(full.body.page.items[2].kind).toBe('assistant');
        expect(full.body.page.items[2].text).toContain('exponential backoff');

        // Pagination via before=<byteOffset> reads only items before that offset.
        const firstNewline = fs.readFileSync(transcriptPath, 'utf8').indexOf('\n') + 1;
        const earlier = await getJson(base, `/api/herdr/archive/chat?id=arch-1&limit=60&before=${firstNewline}`);
        expect(earlier.status).toBe(200);
        expect(earlier.body.page.items).toHaveLength(1);
        expect(earlier.body.page.items[0].text).toContain('Audit the retry policy');

        // Missing file on disk.
        const noFile = await getJson(base, '/api/herdr/archive/chat?id=arch-missing');
        expect(noFile.status).toBe(200);
        expect(noFile.body.error.code).toBe('transcript_not_found');

        // Subagent read-only fetch.
        const sub = await getJson(base, '/api/herdr/archive/subagent?id=arch-1&tool=toolu_sub');
        expect(sub.status).toBe(200);
        expect(sub.body.agent.description).toBe('Check callers');
        expect(sub.body.page.items).toHaveLength(2);

        // Archived list stayed completely unchanged.
        const list = await getJson(base, '/api/herdr/archive');
        expect(list.body.chats.map((c: { id: string }) => c.id)).toEqual(['arch-1', 'arch-missing']);
    });
});
