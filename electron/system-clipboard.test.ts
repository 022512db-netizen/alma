import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ clipboard: { readText: () => '', writeText: () => undefined, has: () => false } }));

import { clipboardTool, readClipboardText, writeClipboardText } from './system-clipboard';

describe('clipboardTool', () => {
    it('picks the platform tool', () => {
        expect(clipboardTool('darwin').write[0]).toBe('pbcopy');
        expect(clipboardTool('win32').read[0]).toBe('powershell.exe');
        expect(clipboardTool('linux', { WAYLAND_DISPLAY: 'wayland-0' }).write[0]).toBe('wl-copy');
        expect(clipboardTool('linux', { DISPLAY: ':0' }).read).toEqual(['xclip', ['-selection', 'clipboard', '-o']]);
    });
});

// Headless (the native app's server), the real clipboard is used: the
// electron shim's is a no-op and a paste from the viewer pasted nothing new.
describe.runIf(process.platform === 'darwin')('headless clipboard on macOS', () => {
    const saved = process.env.ALMA_HEADLESS;
    afterEach(() => {
        if (saved === undefined) delete process.env.ALMA_HEADLESS;
        else process.env.ALMA_HEADLESS = saved;
    });

    it('round-trips text through the system clipboard, without a UTF-8 locale too', async () => {
        process.env.ALMA_HEADLESS = '1';
        const env = { LANG: process.env.LANG, LC_ALL: process.env.LC_ALL, LC_CTYPE: process.env.LC_CTYPE };
        delete process.env.LANG;
        delete process.env.LC_ALL;
        delete process.env.LC_CTYPE;
        const before = await readClipboardText();
        try {
            const text = `粘贴 paste ✓ ${Date.now()}\nline 2`;
            await writeClipboardText(text);
            expect(await readClipboardText()).toBe(text);
        } finally {
            Object.assign(process.env, Object.fromEntries(Object.entries(env).filter(([, v]) => v !== undefined)));
            if (before !== null) await writeClipboardText(before);
        }
    });
});
