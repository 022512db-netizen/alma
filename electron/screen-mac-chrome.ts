/**
 * The Mac's menu bar and Dock, shown or hidden from the phone (Yosei's
 * Session sheet: 菜单栏 / 程序坞). Hidden is macOS's own "automatically
 * hide and show": the bar and the Dock slide in when the pointer reaches
 * their edge, so nothing is out of reach, and the phone's picture gets the
 * room. The Mac's own settings are noted before the first change and put
 * back when the last phone leaves.
 */
import { execFile } from 'node:child_process';
import { helperEnv } from './services/browserAppleScript';

export interface MacChrome {
    /** The menu bar stays on screen (not auto-hidden). */
    menuBar: boolean;
    /** The Dock stays on screen (not auto-hidden). */
    dock: boolean;
}

export type OsaRunner = (script: string) => Promise<string>;

const osascript: OsaRunner = script =>
    new Promise((resolve, reject) => {
        execFile('osascript', ['-e', script], { timeout: 8000, env: helperEnv() }, (err, stdout, stderr) => {
            if (err) reject(new Error((stderr || err.message).trim()));
            else resolve(String(stdout).trim());
        });
    });

/** One defaults key as a boolean; unset is false. */
const readBool = (domain: string, key: string): Promise<boolean> =>
    new Promise(resolve => {
        execFile('defaults', ['read', domain, key], { timeout: 4000 }, (err, stdout) => {
            resolve(!err && /^(1|true|yes)$/i.test(String(stdout).trim()));
        });
    });

/**
 * Read from the preferences themselves, not through System Events: asking
 * System Events is what needs the Automation permission, and a phone only
 * opening the screen must never put that prompt on the Mac.
 */
const readDefaults = async (): Promise<MacChrome | null> => {
    const [menuHidden, dockHidden] = await Promise.all([readBool('NSGlobalDomain', '_HIHideMenuBar'), readBool('com.apple.dock', 'autohide')]);
    return { menuBar: !menuHidden, dock: !dockHidden };
};

/** "true, false" (auto-hide menu bar, auto-hide Dock) → the shown state. */
export function parseChrome(out: string): MacChrome | null {
    const parts = out.split(',').map(s => s.trim().toLowerCase());
    if (parts.length !== 2 || !parts.every(p => p === 'true' || p === 'false')) return null;
    return { menuBar: parts[0] !== 'true', dock: parts[1] !== 'true' };
}

export function chromeScript(want: Partial<MacChrome>): string | null {
    const sets: string[] = [];
    if (typeof want.menuBar === 'boolean') sets.push(`set autohide menu bar to ${!want.menuBar}`);
    if (typeof want.dock === 'boolean') sets.push(`set autohide to ${!want.dock}`);
    if (sets.length === 0) return null;
    return `tell application "System Events" to tell dock preferences\n${sets.join('\n')}\nend tell`;
}

export class MacChromeControl {
    /** The Mac's own settings, from before the first phone changed them. */
    private original: MacChrome | null = null;
    private queue: Promise<unknown> = Promise.resolve();

    constructor(
        private readonly run: OsaRunner = osascript,
        private readonly readNow: () => Promise<MacChrome | null> = readDefaults,
    ) {}

    private serial<T>(f: () => Promise<T>): Promise<T> {
        const next = this.queue.then(f, f);
        this.queue = next.catch(() => undefined);
        return next;
    }

    read(): Promise<MacChrome | null> {
        return this.serial(() => this.readNow());
    }

    /** Sets what the phone asked for; answers the state after. */
    set(want: Partial<MacChrome>): Promise<MacChrome | null> {
        return this.serial(async () => {
            const script = chromeScript(want);
            const before = await this.readNow();
            if (!script || !before) return before;
            if (!this.original) this.original = before;
            await this.run(script);
            return { ...before, ...want };
        });
    }

    /** The phone left: the Mac's own settings again. */
    restore(): Promise<void> {
        return this.serial(async () => {
            const was = this.original;
            this.original = null;
            if (!was) return;
            const script = chromeScript(was);
            if (script) await this.run(script);
        });
    }

    get changed(): boolean {
        return this.original !== null;
    }
}
