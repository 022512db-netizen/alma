// What a key press on a pane's screen sends to the pane, so the screen takes
// the keyboard as a terminal window would. Keys herdr knows go by name, so
// herdr encodes them for the program's own modes (application cursor keys,
// the kitty protocol); the ones it has no name for (Home, End, Page Up/Down,
// Delete, Insert) go as the bytes xterm sends.

export type TerminalInput = { keys: string[] } | { text: string };

type KeyPress = Pick<KeyboardEvent, 'key' | 'code' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>;

const NAMED: Record<string, string> = {
    Enter: 'enter',
    Tab: 'tab',
    Escape: 'esc',
    Backspace: 'backspace',
    ArrowUp: 'up',
    ArrowDown: 'down',
    ArrowLeft: 'left',
    ArrowRight: 'right',
};

/** xterm's sequences: `final` for CSI 1;m <final>, a number for CSI n;m ~. */
const XTERM: Record<string, string | number> = {
    Home: 'H',
    End: 'F',
    Insert: 2,
    Delete: 3,
    PageUp: 5,
    PageDown: 6,
};

const CODE_CHARS: Record<string, string> = {
    Space: 'space',
    Minus: '-',
    Equal: '=',
    BracketLeft: '[',
    BracketRight: ']',
    Backslash: '\\',
    Semicolon: ';',
    Quote: "'",
    Comma: ',',
    Period: '.',
    Slash: '/',
    Backquote: '`',
};

/**
 * What the key press sends, or null to leave it to the page: plain typing
 * arrives as text through the input (input methods included), and ⌘ is the
 * app's, but for the line-editing moves a Mac terminal gives it.
 */
export function terminalInput(e: KeyPress): TerminalInput | null {
    if (e.metaKey) {
        if (e.ctrlKey || e.altKey) return null;
        if (e.key === 'ArrowLeft') return { keys: ['ctrl+a'] };
        if (e.key === 'ArrowRight') return { keys: ['ctrl+e'] };
        if (e.key === 'Backspace') return { keys: ['ctrl+u'] };
        return null;
    }

    const xterm = XTERM[e.key];
    if (xterm !== undefined) {
        const m = 1 + (e.shiftKey ? 1 : 0) + (e.altKey ? 2 : 0) + (e.ctrlKey ? 4 : 0);
        if (typeof xterm === 'string') return { text: m > 1 ? `\x1b[1;${m}${xterm}` : `\x1b[${xterm}` };
        return { text: m > 1 ? `\x1b[${xterm};${m}~` : `\x1b[${xterm}~` };
    }

    const mods = [e.ctrlKey && 'ctrl', e.altKey && 'alt', e.shiftKey && 'shift'].filter(Boolean).join('+');
    const named = NAMED[e.key] ?? (/^F([1-9]|1[0-2])$/.test(e.key) ? e.key.toLowerCase() : null);
    if (named) return { keys: [mods ? `${mods}+${named}` : named] };

    // Typing, unless ⌃ or ⌥ (as Meta, the way terminal users set it) makes it a key.
    if (!e.ctrlKey && !e.altKey) return null;
    const m = /^(?:Key([A-Z])|Digit([0-9]))$/.exec(e.code);
    const key = m ? (m[1] ?? m[2]).toLowerCase() : (CODE_CHARS[e.code] ?? null);
    return key ? { keys: [`${mods}+${key}`] } : null;
}

/**
 * Pasted text as a terminal pastes it: line breaks as Return, and more than
 * one line bracketed, so a shell or an agent takes it whole instead of
 * running it line by line.
 */
export function pastedText(text: string): string {
    const t = text.replace(/\r\n?|\n/g, '\r');
    return t.includes('\r') ? `\x1b[200~${t}\x1b[201~` : t;
}

/**
 * Whether the wheel belongs to the app in the pane rather than to the view.
 * Claude Code's full-screen renderer keeps no lines above the screen for
 * herdr: it scrolls its own transcript on the mouse wheel, as herdr's window
 * passes it on. Alma read nothing more on the wheel there, so the terminal
 * tab never scrolled (Discord: ferock).
 */
export function wheelGoesToApp(pane: { agent: string | null; scrollback?: number | null }): boolean {
    // pi's full-screen mode and omp's full-screen pages scroll themselves too.
    return (pane.agent === 'claude' || pane.agent === 'pi' || pane.agent === 'omp') && pane.scrollback === 0;
}

/**
 * Whether Page Up / Page Down pages the view through the screen and its
 * history rather than going to the app, and which way; null sends the key
 * to the app as xterm's bytes.
 *
 * - Shift+Page Up/Down always pages the view, as in Terminal.app, iTerm2,
 *   Ghostty and xterm.
 * - Plain Page Up/Down pages the view while the view is scrolled back (up
 *   from the bottom, or into history), or when herdr keeps lines above the screen (`scrollback > 0`):
 *   a shell, or an agent drawn in the main screen (pi, omp) that has no
 *   use for the key. A full-screen app (the alternate screen: vim, less,
 *   htop, Claude Code's renderer) keeps none, so herdr says 0 and the key
 *   goes to it; so it does when herdr doesn't say.
 * - With ⌃, ⌥ or ⌘ it is the app's key (or the page's).
 */
export function pageKeyScrollsView(
    e: Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>,
    pane: { scrollback?: number | null },
    scrolledBack: boolean
): 'up' | 'down' | null {
    if (e.key !== 'PageUp' && e.key !== 'PageDown') return null;
    if (e.metaKey || e.ctrlKey || e.altKey) return null;
    const dir = e.key === 'PageUp' ? 'up' : 'down';
    if (e.shiftKey || scrolledBack) return dir;
    return typeof pane.scrollback === 'number' && pane.scrollback > 0 ? dir : null;
}

/** Pixels of wheel that make one notch sent to the app. */
export const WHEEL_NOTCH_PX = 40;

/**
 * Wheel notches as a terminal reports them to an app that tracks the mouse
 * (SGR encoding, at the screen's top-left cell): up for a negative count.
 */
export function wheelInput(notches: number): string {
    const one = notches < 0 ? '\x1b[<64;1;1M' : '\x1b[<65;1;1M';
    return one.repeat(Math.min(Math.abs(Math.trunc(notches)), 10));
}

/** The mouse reports an app asked for, as the pane's herdr reads them off its screen. */
export interface TerminalMouse {
    /** `press`: clicks only; `drag`: motion too while a button is down; `any`: all motion. */
    tracking: 'press' | 'drag' | 'any';
    /** Reports in SGR encoding (1006), else xterm's legacy bytes. */
    sgr: boolean;
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export function mouseFrom(v: any): TerminalMouse | null {
    if (!v || (v.tracking !== 'press' && v.tracking !== 'drag' && v.tracking !== 'any')) return null;
    return { tracking: v.tracking, sgr: v.sgr === true };
}

/**
 * One mouse report, as a terminal sends it to an app that tracks the mouse:
 * `button` 0 left, 1 middle, 2 right (null for motion with none held), at
 * the 1-based cell `col`, `row`. Empty when the app didn't ask for that
 * kind of event, or the cell is past what the legacy encoding can carry.
 */
export function mouseInput(
    mouse: TerminalMouse,
    event: 'press' | 'release' | 'move',
    button: 0 | 1 | 2 | null,
    col: number,
    row: number,
    mods: { shift?: boolean; alt?: boolean; ctrl?: boolean } = {}
): string {
    if (event === 'move' && (mouse.tracking === 'press' || (mouse.tracking === 'drag' && button === null))) return '';
    const x = Math.max(1, Math.trunc(col));
    const y = Math.max(1, Math.trunc(row));
    let code = event === 'move' ? (button ?? 3) + 32 : event === 'release' && !mouse.sgr ? 3 : (button ?? 0);
    if (mods.shift) code += 4;
    if (mods.alt) code += 8;
    if (mods.ctrl) code += 16;
    if (mouse.sgr) return `\x1b[<${code};${x};${y}${event === 'release' ? 'm' : 'M'}`;
    if (x > 223 || y > 223) return '';
    return `\x1b[M${String.fromCharCode(32 + code, 32 + x, 32 + y)}`;
}
