/**
 * Kitty Graphics Protocol — inline image display for supported terminals.
 *
 * When running inside tmux, escapes are wrapped in DCS passthrough format
 * (requires `set -g allow-passthrough on` in tmux.conf).
 *
 * Ref: https://sw.kovidgoyal.net/kitty/graphics-protocol/
 */

const inTmux = !!process.env.TMUX;

/** Wrap a single escape sequence in tmux DCS passthrough if needed. */
function wrapEscape(esc: string): string {
    if (!inTmux) return esc;
    // eslint-disable-next-line no-control-regex
    return '\x1bPtmux;' + esc.replace(/\x1b/g, '\x1b\x1b') + '\x1b\\';
}

/** Check if the terminal likely supports the Kitty graphics protocol. */
export function supportsKittyGraphics(): boolean {
    if (!process.stdout.isTTY) return false;

    const term = (process.env.TERM ?? '').toLowerCase();
    const termProgram = (process.env.TERM_PROGRAM ?? '').toLowerCase();

    if (term.includes('kitty') || process.env.KITTY_WINDOW_ID) return true;
    if (termProgram.includes('wezterm')) return true;
    if (termProgram.includes('ghostty')) return true;
    if (termProgram.includes('konsole')) return true;

    return false;
}

/**
 * Build the Kitty graphics escape to transmit & display a PNG image.
 * Only `c` (columns) is specified — the terminal auto-calculates rows
 * to maintain the image's native aspect ratio (square icon → square display).
 *
 * @param pngData  Raw PNG file contents
 * @param cols     Display width in terminal columns
 * @param rows     Optional display height in terminal rows (auto-calculated if omitted)
 */
export function kittyImageEscape(pngData: Buffer, cols: number, rows?: number): string {
    const b64 = pngData.toString('base64');
    const CHUNK = 4096;
    const sizeParams = rows ? `c=${cols},r=${rows}` : `c=${cols}`;

    if (b64.length <= CHUNK) {
        return wrapEscape(`\x1b_Ga=T,f=100,t=d,${sizeParams};${b64}\x1b\\`);
    }

    // Multi-chunk transfer
    const parts: string[] = [];
    for (let i = 0; i < b64.length; i += CHUNK) {
        parts.push(b64.slice(i, i + CHUNK));
    }

    let out = wrapEscape(`\x1b_Ga=T,f=100,t=d,${sizeParams},m=1;${parts[0]}\x1b\\`);
    for (let i = 1; i < parts.length - 1; i++) {
        out += wrapEscape(`\x1b_Gm=1;${parts[i]}\x1b\\`);
    }
    out += wrapEscape(`\x1b_Gm=0;${parts[parts.length - 1]}\x1b\\`);
    return out;
}

/** Delete all placed Kitty graphics images. */
export function kittyDeleteAll(): string {
    return wrapEscape('\x1b_Ga=d,q=2;\x1b\\');
}
