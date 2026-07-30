import { describe, it, expect, beforeAll, afterAll } from 'vitest';
import { execSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import * as https from 'node:https';
import * as tls from 'node:tls';
import { Agent, fetch as undiciFetch } from 'undici';
import { resolveCaCertPath, loadCaBundle, expandTilde } from './customCa';

describe('expandTilde', () => {
    it('expands ~ and ~/ against the home directory', () => {
        expect(expandTilde('~', '/home/u')).toBe('/home/u');
        expect(expandTilde('~/certs/ca.pem', '/home/u')).toBe(path.join('/home/u', 'certs/ca.pem'));
    });

    it('leaves absolute and relative paths untouched', () => {
        expect(expandTilde('/etc/ssl/ca.pem', '/home/u')).toBe('/etc/ssl/ca.pem');
        expect(expandTilde('certs/ca.pem', '/home/u')).toBe('certs/ca.pem');
        // ~user expansion is a shell feature we deliberately don't emulate
        expect(expandTilde('~other/ca.pem', '/home/u')).toBe('~other/ca.pem');
    });
});

describe('resolveCaCertPath', () => {
    it('prefers the explicit setting over environment variables', () => {
        expect(resolveCaCertPath('/settings/ca.pem', { SSL_CERT_FILE: '/env/ssl.pem' } as NodeJS.ProcessEnv)).toBe('/settings/ca.pem');
    });

    it('falls back through the conventional env vars in order', () => {
        expect(resolveCaCertPath(undefined, { SSL_CERT_FILE: '/env/ssl.pem', REQUESTS_CA_BUNDLE: '/env/req.pem' } as NodeJS.ProcessEnv)).toBe('/env/ssl.pem');
        expect(resolveCaCertPath(undefined, { REQUESTS_CA_BUNDLE: '/env/req.pem' } as NodeJS.ProcessEnv)).toBe('/env/req.pem');
        expect(resolveCaCertPath(undefined, { NODE_EXTRA_CA_CERTS: '/env/extra.pem' } as NodeJS.ProcessEnv)).toBe('/env/extra.pem');
        expect(resolveCaCertPath(undefined, {} as NodeJS.ProcessEnv)).toBeUndefined();
        expect(resolveCaCertPath('   ', {} as NodeJS.ProcessEnv)).toBeUndefined();
    });

    it('expands ~ in both the setting and env var candidates', () => {
        expect(resolveCaCertPath('~/certs/ca.pem', {} as NodeJS.ProcessEnv)).toBe(path.join(os.homedir(), 'certs/ca.pem'));
        expect(resolveCaCertPath(undefined, { SSL_CERT_FILE: '~/env-ca.pem' } as NodeJS.ProcessEnv)).toBe(path.join(os.homedir(), 'env-ca.pem'));
    });
});

describe('loadCaBundle', () => {
    it('rejects files with no PEM certificate blocks', () => {
        const p = path.join(os.tmpdir(), `alma-ca-test-${process.pid}-empty.pem`);
        fs.writeFileSync(p, 'not a certificate');
        try {
            expect(() => loadCaBundle(p)).toThrow(/no PEM certificate blocks/);
        } finally {
            fs.unlinkSync(p);
        }
    });

    it('throws on unreadable paths', () => {
        expect(() => loadCaBundle('/nonexistent/alma-ca-test.pem')).toThrow();
    });
});

// Real-TLS round trip: a local HTTPS server with a self-signed cert must be
// REJECTED by default trust and ACCEPTED once its cert is in the CA bundle —
// exactly the corporate-proxy (Zscaler) situation from the report.
describe('custom CA bundle end-to-end TLS trust', () => {
    let dir: string;
    let server: https.Server | null = null;
    let port = 0;
    let certPath = '';
    let opensslOk = true;

    beforeAll(async () => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-ca-e2e-'));
        certPath = path.join(dir, 'cert.pem');
        const keyPath = path.join(dir, 'key.pem');
        try {
            execSync(
                `openssl req -x509 -newkey rsa:2048 -keyout "${keyPath}" -out "${certPath}" -days 2 -nodes ` +
                    `-subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"`,
                { stdio: 'ignore' }
            );
        } catch {
            opensslOk = false;
            return;
        }
        server = https.createServer({ key: fs.readFileSync(keyPath), cert: fs.readFileSync(certPath) }, (_req, res) => {
            res.writeHead(200, { 'content-type': 'application/json' });
            res.end('{"ok":true}');
        });
        await new Promise<void>(resolve => server!.listen(0, '127.0.0.1', resolve));
        port = (server!.address() as { port: number }).port;
    });

    afterAll(async () => {
        if (server) await new Promise<void>(resolve => server!.close(() => resolve()));
        fs.rmSync(dir, { recursive: true, force: true });
    });

    it('default trust REJECTS the self-signed endpoint', async () => {
        if (!opensslOk) return; // openssl unavailable — covered on CI
        await expect(undiciFetch(`https://localhost:${port}/`)).rejects.toThrow();
    });

    it('an Agent carrying the loaded bundle ACCEPTS it (and still includes system roots)', async () => {
        if (!opensslOk) return;
        const ca = loadCaBundle(certPath);
        // additive: built-in roots preserved
        expect(ca.length).toBe(tls.rootCertificates.length + 1);
        const agent = new Agent({ connect: { ca } });
        try {
            const res = await undiciFetch(`https://localhost:${port}/`, { dispatcher: agent });
            expect(res.status).toBe(200);
            expect(await res.json()).toEqual({ ok: true });
        } finally {
            await agent.close();
        }
    });
});
