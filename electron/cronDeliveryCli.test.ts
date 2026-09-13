import { afterAll, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { createServer, type Server } from 'node:http';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { resolve } from 'node:path';
import type { CronJobPayload } from './services/cronService';

const run = promisify(execFile);

describe('real cron CLI external target routing', () => {
    let server: Server;
    let base: string;
    const writes: Array<{ method: string; payload: CronJobPayload }> = [];
    let existingPayload: CronJobPayload;
    beforeAll(async () => {
        server = createServer(async (request, response) => {
            response.setHeader('Content-Type', 'application/json');
            if (request.url?.startsWith('/api/threads/')) {
                response.statusCode = request.url.endsWith('/alma-thread') ? 200 : 404;
                response.end('{}');
                return;
            }
            if (request.method === 'GET') {
                response.end(JSON.stringify([{ id: 'fixture-job', name: 'fixture', payload: existingPayload }]));
                return;
            }
            let body = '';
            for await (const chunk of request) body += chunk;
            const record = JSON.parse(body);
            writes.push({ method: request.method!, payload: record.payload });
            response.end(JSON.stringify({ id: 'fixture-job', ...record }));
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
        const address = server.address();
        if (!address || typeof address === 'string') throw new Error('Missing test server port');
        base = `http://127.0.0.1:${address.port}`;
    });
    beforeEach(() => {
        writes.length = 0;
        existingPayload = { deliverTo: '-123' };
    });
    afterAll(async () => {
        await new Promise<void>(resolve => server.close(() => resolve()));
    });
    const cli = (...args: string[]) => run(process.execPath, [resolve('bin/alma'), 'cron', ...args], { env: { ...process.env, ALMA_API_URL: base } });
    const add = (...args: string[]) => cli('add', 'fixture', 'at', '2099-01-01T00:00:00Z', ...args);

    it('retains legacy Telegram targets without inventing a platform', async () => {
        await add('--deliver-to', '-123');
        expect(writes).toEqual([{ method: 'POST', payload: { deliverTo: '-123' } }]);
    });
    it('persists the exact explicit Discord platform and target', async () => {
        await add('--delivery-platform', 'discord', '--deliver-to', '123456789012345678');
        expect(writes).toEqual([{ method: 'POST', payload: { deliveryPlatform: 'discord', deliverTo: '123456789012345678' } }]);
    });
    it.each([
        ['--delivery-platform', 'invented'],
        ['--delivery-platform'],
        ['--deliver-to', 'alma-thread'],
        ['--delivery-platform', 'discord', '--deliver-to', '-123'],
        ['--delivery-platform', 'discord', '--deliver-to', '@channel'],
    ])('refuses invalid targets/platforms before creation: %j', async (...args) => {
        await expect(add(...args)).rejects.toMatchObject({ code: 1 });
        expect(writes).toHaveLength(0);
    });
    it('revalidates an existing target when only its platform is changed', async () => {
        await expect(cli('update', 'fixture-job', '--delivery-platform', 'discord')).rejects.toMatchObject({ code: 1 });
        expect(writes).toHaveLength(0);
    });
    it('uses the existing Discord platform when updating only its target', async () => {
        existingPayload = { deliverTo: '123', deliveryPlatform: 'discord' };
        await expect(cli('update', 'fixture-job', '--deliver-to', '-123')).rejects.toMatchObject({ code: 1 });
        expect(writes).toHaveLength(0);
        await cli('update', 'fixture-job', '--deliver-to', '456');
        expect(writes).toEqual([{ method: 'PUT', payload: { deliverTo: '456' } }]);
    });
    it('allows an explicit platform and target update together without guessing', async () => {
        await cli('update', 'fixture-job', '--delivery-platform', 'discord', '--deliver-to', '456');
        expect(writes).toEqual([{ method: 'PUT', payload: { deliveryPlatform: 'discord', deliverTo: '456' } }]);
    });
});
