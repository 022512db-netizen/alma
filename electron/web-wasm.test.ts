import fs from 'fs';
import http from 'http';
import os from 'os';
import path from 'path';
import zlib from 'zlib';
import express from 'express';
import type { AddressInfo } from 'net';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { webWasmHandler } from './web-wasm';

const wasm = Buffer.from(Array.from({ length: 50_000 }, (_, i) => i % 251));
let dir = '';
let server: http.Server;
let base = '';

function get(p: string, encoding?: string): Promise<{ status: number; headers: http.IncomingHttpHeaders; body: Buffer }> {
    return new Promise((resolve, reject) => {
        http.get(base + p, { headers: encoding ? { 'Accept-Encoding': encoding } : {} }, res => {
            const parts: Buffer[] = [];
            res.on('data', c => parts.push(c));
            res.on('end', () => resolve({ status: res.statusCode ?? 0, headers: res.headers, body: Buffer.concat(parts) }));
        }).on('error', reject);
    });
}

beforeAll(async () => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'web-wasm-'));
    fs.writeFileSync(path.join(dir, 'alma.abc.wasm.gz'), zlib.gzipSync(wasm));
    fs.writeFileSync(path.join(dir, 'both.wasm.gz'), zlib.gzipSync(wasm));
    fs.writeFileSync(path.join(dir, 'both.wasm'), wasm);
    const app = express();
    app.get(/^\/[\w.-]+\.wasm$/, webWasmHandler(dir));
    app.use(express.static(dir));
    server = app.listen(0, '127.0.0.1');
    await new Promise(r => server.once('listening', r));
    base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterAll(() => {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
});

describe('webWasmHandler', () => {
    it('sends the gzipped copy as is to a browser that takes gzip', async () => {
        const r = await get('/alma.abc.wasm', 'gzip, deflate, br');
        expect(r.status).toBe(200);
        expect(r.headers['content-encoding']).toBe('gzip');
        expect(r.headers['content-type']).toBe('application/wasm');
        expect(zlib.gunzipSync(r.body).equals(wasm)).toBe(true);
    });

    it('unzips it for one that takes no gzip, with no plain copy shipped', async () => {
        const r = await get('/alma.abc.wasm', 'identity');
        expect(r.status).toBe(200);
        expect(r.headers['content-encoding']).toBeUndefined();
        expect(r.headers['content-type']).toBe('application/wasm');
        expect(r.body.equals(wasm)).toBe(true);
    });

    it('leaves a plain copy, where there is one, to the static files', async () => {
        const r = await get('/both.wasm', 'identity');
        expect(r.status).toBe(200);
        expect(r.body.equals(wasm)).toBe(true);
    });

    it('falls through when there is nothing', async () => {
        expect((await get('/missing.wasm', 'gzip')).status).toBe(404);
    });
});
