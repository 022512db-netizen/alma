import { describe, expect, it } from 'vitest';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { fetch as undiciFetch } from 'undici';
import { createProxyDispatcher } from './proxy-dispatcher';

// The dispatcher embedding.worker.ts installs for its own fetch, built
// without network.ts's database (Discord: xiangri1124).
describe('createProxyDispatcher', () => {
    it('sends a request through the given http proxy', async () => {
        const seen: string[] = [];
        // undici tunnels every request with CONNECT; the proxy answers as the origin.
        const proxy = http.createServer();
        proxy.on('connect', (req, socket) => {
            seen.push(req.url ?? '');
            socket.write('HTTP/1.1 200 Connection Established\r\n\r\n');
            socket.once('data', () => {
                socket.end('HTTP/1.1 200 OK\r\nContent-Length: 9\r\nConnection: close\r\n\r\nvia proxy');
            });
        });
        await new Promise<void>(r => proxy.listen(0, '127.0.0.1', r));
        const port = (proxy.address() as AddressInfo).port;
        const dispatcher = createProxyDispatcher({ enabled: true, type: 'http', host: '127.0.0.1', port }, undefined);
        try {
            const res = await undiciFetch('http://models.invalid/x.onnx', { dispatcher });
            expect(await res.text()).toBe('via proxy');
            expect(seen).toEqual(['models.invalid:80']);
        } finally {
            await dispatcher.close();
            proxy.close();
        }
    });
});
