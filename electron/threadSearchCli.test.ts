import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { createServer, type Server } from 'node:http';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { resolve } from 'node:path';

const run = promisify(execFile);
describe('real thread search CLI source membership', () => {
    let server: Server;
    let base: string;
    const paths: string[] = [];
    const rows = [
        { id: 'source-a', title: 'Record A', workspaceId: 'project /一', workspaceName: 'Project, not a thread' },
        { id: 'source-b', title: 'Project, not a thread', workspaceId: null, workspaceName: null },
    ];
    beforeAll(async () => {
        server = createServer((req, res) => {
            paths.push(req.url!);
            res.setHeader('Content-Type', 'application/json');
            res.end(JSON.stringify(rows.map(row => ({ ...row, messages: [{ text: 'DO-NOT-DUMP-PRIVATE-BODY' }] }))));
        });
        await new Promise<void>(done => server.listen(0, '127.0.0.1', done));
        base = `http://127.0.0.1:${(server.address() as { port: number }).port}`;
    });
    afterAll(async () => {
        await new Promise<void>(done => server.close(() => done()));
    });
    const cli = (...args: string[]) =>
        run(process.execPath, [resolve('bin/alma'), 'thread', 'search', ...args], { env: { ...process.env, ALMA_API_URL: base } });
    it('distinguishes actual project metadata from a similarly named thread', async () => {
        const { stdout } = await cli('Record');
        expect(stdout).toContain('SOURCE DISCOVERY ONLY');
        expect(stdout).toContain('project: project /一  Project, not a thread');
        expect(stdout).toContain('project: (unclassified)');
    });
    it('encodes project scope separately from the search query and preserves JSON metadata', async () => {
        const { stdout } = await cli('Record A', '--project', 'project /一', '--json');
        const url = new URL(paths.at(-1)!, base);
        expect(url.searchParams.get('q')).toBe('Record A');
        expect(url.searchParams.get('workspaceId')).toBe('project /一');
        expect(url.searchParams.get('metadataOnly')).toBe('1');
        expect(JSON.parse(stdout)).toEqual(rows);
        expect(stdout).not.toContain('DO-NOT-DUMP-PRIVATE-BODY');
    });
    it.each([['--project'], ['Record', '--project', '--json'], ['Record', '--project', 'p', '--project', 'q'], ['Record', '--unknown'], ['--json']])(
        'rejects malformed flags before retrieval %j',
        async (...args) => {
            const count = paths.length;
            await expect(cli(...args)).rejects.toMatchObject({ code: 1 });
            expect(paths).toHaveLength(count);
        }
    );
});
