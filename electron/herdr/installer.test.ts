import fs from 'fs';
import http from 'http';
import type { AddressInfo } from 'net';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { classifyFailure, InstallError, largestNewFile, lastMeaningfulLine, LogTail, runInstaller, type InstallerProgress } from './installer';

describe('installer output', () => {
    it('keeps whole lines without colours, the last ones only', () => {
        const t = new LogTail(3);
        t.write('out', '\x1b[1mone\x1b[0m\ntw');
        t.write('out', 'o\nthree\r\nfour\npart');
        expect(t.text()).toBe('two\nthree\nfour\npart');
    });

    it('picks the line that says what went wrong', () => {
        expect(lastMeaningfulLine('$ curl x | sh\nDownloading…\nhc: download failed: https://x\n')).toBe('hc: download failed: https://x');
        expect(lastMeaningfulLine('Setting up…\nall done')).toBe('all done');
        expect(lastMeaningfulLine('')).toBe('');
    });

    it('tells what kind of failure it was', () => {
        expect(classifyFailure('curl: (6) Could not resolve host: releases.herdr.dev')).toBe('network');
        expect(classifyFailure('cannot reach claude.ai: ECONNRESET')).toBe('network');
        expect(classifyFailure('see https://www.anthropic.com/supported-countries')).toBe('region');
        expect(classifyFailure('hc: the download is damaged (checksum mismatch); try again')).toBe('checksum');
        expect(classifyFailure('cp: write error: No space left on device')).toBe('disk');
        expect(classifyFailure('mkdir: /Users/u/.local/bin: Permission denied')).toBe('permission');
        expect(classifyFailure('hc: no build for riscv64')).toBe('unsupported');
        expect(classifyFailure('hc: needs tar')).toBe('needs');
        expect(classifyFailure('something odd')).toBe('failed');
    });

    it('measures the largest file written since the run began', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-inst-test-'));
        try {
            fs.mkdirSync(path.join(dir, 'tmp.abc'));
            fs.writeFileSync(path.join(dir, 'tmp.abc', 'hc.tar.gz'), Buffer.alloc(1234));
            fs.writeFileSync(path.join(dir, 'small'), 'x');
            expect(largestNewFile(dir, Date.now() - 1_000)).toBe(1234);
            expect(largestNewFile(path.join(dir, 'nope'), 0)).toBe(0);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});

describe.skipIf(process.platform === 'win32')('running an official installer', () => {
    let server: http.Server;
    let base = '';
    const scripts: Record<string, string> = {
        // Downloads into the temp folder as the real ones do (mktemp honours TMPDIR).
        '/ok.sh': 'set -eu\nt=$(mktemp -d)\nhead -c 4000 /dev/zero > "$t/hc.tar.gz"\necho "hc 1.0 installed."\n',
        '/fail.sh': 'echo "Downloading…"\necho "hc: download failed: https://releases.herdr.dev/x" >&2\nexit 1\n',
        '/ask.sh': 'if [ -t 0 ]; then read -r a; fi\nif ( : </dev/tty ) 2>/dev/null; then echo "has a terminal" >&2; exit 3; fi\necho asked-nothing\n',
        '/page': '<!doctype html><html>captive portal</html>',
    };

    beforeAll(async () => {
        server = http.createServer((req, res) => {
            const body = scripts[req.url ?? ''];
            if (body === undefined) {
                res.statusCode = 404;
                res.end();
                return;
            }
            res.end(body);
        });
        await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => new Promise<void>(r => server.close(() => r())));

    const env = () => {
        const e: NodeJS.ProcessEnv = { ...process.env };
        for (const k of ['http_proxy', 'https_proxy', 'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'all_proxy']) delete e[k];
        return e;
    };

    it('runs it with no terminal and reports the download against its size', async () => {
        const seen: InstallerProgress[] = [];
        const r = await runInstaller({ name: 'Test', script: `${base}/ok.sh`, shell: 'sh', env: env(), size: async () => 4000 }, p => seen.push(p));
        expect(r.log).toContain('hc 1.0 installed.');
        expect(seen[0]).toEqual({ step: 'download' });
        expect(seen.at(-1)).toEqual({ step: 'install', progress: 1 });
    });

    it('never waits for an answer', async () => {
        const r = await runInstaller({ name: 'Test', script: `${base}/ask.sh`, shell: 'sh', env: env() }, () => {});
        expect(r.log).toContain('asked-nothing');
    });

    it("fails with the script's own words, a code and the whole output", async () => {
        const err = await runInstaller({ name: 'Test', script: `${base}/fail.sh`, shell: 'sh', env: env() }, () => {}).catch(e => e);
        expect(err).toBeInstanceOf(InstallError);
        expect(err.message).toBe('download failed: https://releases.herdr.dev/x');
        expect(err.code).toBe('network');
        expect(err.log).toContain('Downloading…');
    });

    it("says so when the installer can't be fetched or a web page comes back", async () => {
        const missing = await runInstaller({ name: 'Test', script: `${base}/missing.sh`, shell: 'sh', env: env() }, () => {}).catch(e => e);
        expect(missing.code).toBe('network');
        expect(missing.message).toContain('HTTP 404');
        const page = await runInstaller({ name: 'Test', script: `${base}/page`, shell: 'sh', env: env() }, () => {}).catch(e => e);
        expect(page.code).toBe('network');
        expect(page.message).toContain('web page');
    });

    it('stops one that runs too long', async () => {
        scripts['/slow.sh'] = 'sleep 30\n';
        const err = await runInstaller({ name: 'Test', script: `${base}/slow.sh`, shell: 'sh', env: env(), timeoutMs: 300 }, () => {}).catch(e => e);
        expect(err.code).toBe('timeout');
    });
});
