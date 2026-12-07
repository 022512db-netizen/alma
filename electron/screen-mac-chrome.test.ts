import { describe, expect, it } from 'vitest';
import { chromeScript, MacChromeControl, parseChrome } from './screen-mac-chrome';

/** A fake System Events: dock preferences as two booleans. */
function fakeMac(menuHidden = false, dockHidden = false) {
    const state = { menuHidden, dockHidden };
    const scripts: string[] = [];
    const read = async () => ({ menuBar: !state.menuHidden, dock: !state.dockHidden });
    const run = async (script: string) => {
        scripts.push(script);
        const menu = /autohide menu bar to (true|false)/.exec(script);
        if (menu) state.menuHidden = menu[1] === 'true';
        const dock = /set autohide to (true|false)/.exec(script);
        if (dock) state.dockHidden = dock[1] === 'true';
        return '';
    };
    return { state, scripts, run, read };
}

describe('screen-mac-chrome', () => {
    it('reads auto-hide as hidden', () => {
        expect(parseChrome('true, false')).toEqual({ menuBar: false, dock: true });
        expect(parseChrome('false, true')).toEqual({ menuBar: true, dock: false });
        expect(parseChrome('nope')).toBeNull();
    });

    it('sets only what was asked', () => {
        expect(chromeScript({ dock: false })).toContain('set autohide to true');
        expect(chromeScript({ dock: false })).not.toContain('menu bar');
        expect(chromeScript({ menuBar: true })).toContain('set autohide menu bar to false');
        expect(chromeScript({})).toBeNull();
    });

    it('hides, then puts back the Mac\'s own settings when the phone leaves', async () => {
        const mac = fakeMac(false, true);
        const c = new MacChromeControl(mac.run, mac.read);
        expect(await c.set({ menuBar: false })).toEqual({ menuBar: false, dock: false });
        expect(await c.set({ dock: true })).toEqual({ menuBar: false, dock: true });
        expect(c.changed).toBe(true);
        await c.restore();
        expect(mac.state).toEqual({ menuHidden: false, dockHidden: true });
        expect(c.changed).toBe(false);
        // Nothing changed since: nothing to put back.
        const n = mac.scripts.length;
        await c.restore();
        expect(mac.scripts.length).toBe(n);
    });

    it('keeps going after a failed call', async () => {
        let fail = true;
        const mac = fakeMac();
        const c = new MacChromeControl(async s => {
            if (fail) {
                fail = false;
                throw new Error('not allowed');
            }
            return mac.run(s);
        }, mac.read);
        await expect(c.set({ dock: false })).rejects.toThrow('not allowed');
        expect(await c.set({ dock: false })).toEqual({ menuBar: true, dock: false });
    });
});
