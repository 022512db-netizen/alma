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
