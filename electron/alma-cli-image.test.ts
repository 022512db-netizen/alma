import { execFile } from 'node:child_process';
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { afterEach, describe, expect, it } from 'vitest';

const execFileAsync = promisify(execFile);
const cliPath = path.resolve(process.cwd(), 'bin/alma');
const generatedPaths: string[] = [];

async function readJson(req: IncomingMessage): Promise<unknown> {
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(Buffer.from(chunk));
    return JSON.parse(Buffer.concat(chunks).toString('utf8'));
}

function sendJson(res: ServerResponse, body: unknown): void {
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(body));
}

afterEach(async () => {
    await Promise.all(generatedPaths.splice(0).map(file => rm(file, { force: true })));
});

describe('alma image CLI', () => {
    it('lists image models from every provider exposed by the app, marking the configured default', async () => {
        const seen: string[] = [];
        const server = createServer((req, res) => {
            seen.push(req.url || '');
            if (req.url === '/api/settings') {
                sendJson(res, { imageGen: { model: 'openrouter:microsoft/mai-image-2.6' } });
                return;
            }
            sendJson(res, {
                models: [
                    {
                        value: 'openrouter:microsoft/mai-image-2.6-flash',
                        label: 'microsoft/mai-image-2.6-flash · OpenRouter',
                        provider: 'OpenRouter',
                    },
                    {
                        value: 'openrouter:microsoft/mai-image-2.6',
                        label: 'microsoft/mai-image-2.6 · OpenRouter',
                        provider: 'OpenRouter',
                    },
                ],
                best: 'openrouter:microsoft/mai-image-2.6-flash',
                hasGoogle: false,
            });
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));

        try {
            const address = server.address();
            if (!address || typeof address === 'string') throw new Error('Test server did not bind to TCP');
            const { stdout } = await execFileAsync(process.execPath, [cliPath, 'image', 'models'], {
                env: { ...process.env, ALMA_API_URL: `http://127.0.0.1:${address.port}` },
            });
            expect(seen).toEqual(['/api/image/models', '/api/settings']);
            expect(stdout).toContain('microsoft/mai-image-2.6-flash · OpenRouter');
            expect(stdout).toContain('openrouter:microsoft/mai-image-2.6-flash');
            // The `*` marks what runs when --model is omitted: the user's configured
            // default, NOT the server's auto pick (alma-releases#65).
            expect(stdout).toContain('* microsoft/mai-image-2.6 · OpenRouter');
            expect(stdout).toContain("* openrouter:microsoft/mai-image-2.6 — used when you omit --model (the user's configured default)");
            expect(stdout).not.toContain('* microsoft/mai-image-2.6-flash · OpenRouter');
        } finally {
            await new Promise<void>((resolve, reject) => server.close(error => (error ? reject(error) : resolve())));
        }
    });

    it('uses OpenRouter /images JSON input_references for a reference image', async () => {
        const tempDir = await mkdtemp(path.join(tmpdir(), 'alma-cli-image-'));
        const referencePath = path.join(tempDir, 'reference.jpg');
        await writeFile(referencePath, Buffer.from('reference-image'));
        let receivedBody: Record<string, unknown> | undefined;
        let receivedUrl = '';
        let receivedHeaders: IncomingMessage['headers'] | undefined;

        const server = createServer(async (req, res) => {
            if (req.url === '/api/settings') {
                sendJson(res, { imageGen: { aspectRatio: '16:9' } });
                return;
            }
            if (req.url === '/api/providers') {
                const address = server.address();
                if (!address || typeof address === 'string') throw new Error('Test server did not bind to TCP');
                sendJson(res, [
                    {
                        id: 'openrouter',
                        name: 'OpenRouter',
                        type: 'openrouter',
                        apiKey: 'test-key',
                        baseURL: `http://127.0.0.1:${address.port}/v1`,
                        customHeaders: JSON.stringify({ 'X-Test-Header': 'kept' }),
                        enabled: true,
                    },
                ]);
                return;
            }
            receivedUrl = req.url || '';
            receivedHeaders = req.headers;
            receivedBody = (await readJson(req)) as Record<string, unknown>;
            sendJson(res, { data: [{ b64_json: Buffer.from('generated-image').toString('base64'), media_type: 'image/webp' }] });
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));

        try {
            const address = server.address();
            if (!address || typeof address === 'string') throw new Error('Test server did not bind to TCP');
            const { stdout } = await execFileAsync(
                process.execPath,
                [cliPath, 'image', 'generate', '--model', 'openrouter:microsoft/mai-image-2.6-flash', '--reference', referencePath, 'keep this face'],
                { env: { ...process.env, ALMA_API_URL: `http://127.0.0.1:${address.port}` } }
            );
            const outputPath = stdout.trim();
            generatedPaths.push(outputPath);

            expect(receivedUrl).toBe('/v1/images');
            expect(receivedHeaders?.authorization).toBe('Bearer test-key');
            expect(receivedHeaders?.['x-test-header']).toBe('kept');
            expect(receivedBody).toEqual({
                model: 'microsoft/mai-image-2.6-flash',
                prompt: 'keep this face',
                input_references: [
                    {
                        type: 'image_url',
                        image_url: { url: `data:image/jpeg;base64,${Buffer.from('reference-image').toString('base64')}` },
                    },
                ],
                aspect_ratio: '16:9',
            });
            expect(outputPath).toMatch(/\.webp$/);
            expect(await readFile(outputPath, 'utf8')).toBe('generated-image');
        } finally {
            await rm(tempDir, { recursive: true, force: true });
            await new Promise<void>((resolve, reject) => server.close(error => (error ? reject(error) : resolve())));
        }
    });

    it('warns loudly when an explicit --model overrides the configured image model', async () => {
        const server = createServer(async (req, res) => {
            if (req.url === '/api/settings') {
                sendJson(res, { imageGen: { model: 'openrouter:microsoft/mai-image-2.6' } });
                return;
            }
            if (req.url === '/api/providers') {
                const address = server.address();
                if (!address || typeof address === 'string') throw new Error('Test server did not bind to TCP');
                sendJson(res, [
                    {
                        id: 'openrouter',
                        name: 'OpenRouter',
                        type: 'openrouter',
                        apiKey: 'test-key',
                        baseURL: `http://127.0.0.1:${address.port}/v1`,
                        enabled: true,
                    },
                ]);
                return;
            }
            await readJson(req);
            sendJson(res, { data: [{ b64_json: Buffer.from('generated-image').toString('base64'), media_type: 'image/webp' }] });
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));

        try {
            const address = server.address();
            if (!address || typeof address === 'string') throw new Error('Test server did not bind to TCP');
            const { stdout, stderr } = await execFileAsync(
                process.execPath,
                [cliPath, 'image', 'generate', '--model', 'openrouter:google/gemini-3.1-flash-image', 'a cat'],
                { env: { ...process.env, ALMA_API_URL: `http://127.0.0.1:${address.port}` } }
            );
            generatedPaths.push(stdout.trim());
            expect(stderr).toContain('overrides the configured image model (openrouter:microsoft/mai-image-2.6)');
        } finally {
            await new Promise<void>((resolve, reject) => server.close(error => (error ? reject(error) : resolve())));
        }
    });
});
