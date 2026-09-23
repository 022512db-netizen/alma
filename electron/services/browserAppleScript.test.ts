import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';

import { describe, expect, it } from 'vitest';

import { AppleScriptTimeoutError, getBrowserAppleScript, runAppleScript } from './browserAppleScript';

const BROWSERS = [
    'com.google.Chrome',
    'com.microsoft.edgemac',
    'company.thebrowser.Browser',
    'com.thebrowser.dia',
    'com.apple.Safari',
    'com.apple.SafariTechnologyPreview',
];

describe('getBrowserAppleScript', () => {
    it('addresses every browser by bundle id, never by name', () => {
        for (const id of BROWSERS) {
            const script = getBrowserAppleScript(id);
            expect(script).toContain(`tell application id "${id}"`);
            expect(script).not.toMatch(/tell application "/);
        }
    });

    it('returns null for apps it does not script', () => {
        expect(getBrowserAppleScript('com.apple.finder')).toBeNull();
        expect(getBrowserAppleScript('org.mozilla.firefox')).toBeNull();
    });

    // Compiling only (no Apple Events sent, so no consent prompt): a browser's
    // terms resolve through its id, and a missing one fails with -1728 instead
    // of opening a "Where is …?" chooser.
    it.runIf(process.platform === 'darwin')('compiles against installed browsers and fails quietly for missing ones', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'browser-osa-'));
        const compile = (script: string) => execFileSync('osacompile', ['-o', path.join(dir, 'x.scpt'), '-e', script], { stdio: 'pipe', timeout: 10_000 });
        try {
            expect(() => compile(getBrowserAppleScript('com.apple.Safari')!)).not.toThrow();
            const missing = getBrowserAppleScript('com.google.Chrome')!.replace('com.google.Chrome', 'com.example.no-such-browser');
            expect(() => compile(missing)).toThrow(/-1728/);
            for (const id of BROWSERS) {
                try {
                    compile(getBrowserAppleScript(id)!);
                } catch (err) {
                    expect(String((err as { stderr?: Buffer }).stderr ?? err), id).toMatch(/-1728/);
                }
            }
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});

describe.runIf(process.platform === 'darwin')('runAppleScript', () => {
    it('returns the script result', async () => {
        await expect(runAppleScript('return "ok"', 5_000)).resolves.toBe('ok');
    });

    it('reports a timeout as its own error so the caller can stop polling', async () => {
        await expect(runAppleScript('delay 5', 300)).rejects.toBeInstanceOf(AppleScriptTimeoutError);
    });
});
