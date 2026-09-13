export const MAX_TEXT_READ_LINES = 2000;
export const MAX_TEXT_READ_BYTES = 50 * 1024;

/** Line pagination must never advance past bytes that were not returned. */
export function readTextPage(
    text: string,
    offset = 1,
    limit = MAX_TEXT_READ_LINES,
    formatLine?: (line: string, number: number) => string
): { content: string } {
    const lines = text.split(/\r?\n/);
    const start = Math.max(0, Math.min(offset - 1, lines.length));
    const end = Math.min(lines.length, start + Math.min(limit, MAX_TEXT_READ_LINES));
    const output: string[] = [];
    let bytes = 0;
    for (let index = start; index < end; index++) {
        const line = formatLine ? formatLine(lines[index], index + 1) : lines[index];
        const nextBytes = bytes + (output.length ? 1 : 0) + Buffer.byteLength(line, 'utf8');
        if (nextBytes > MAX_TEXT_READ_BYTES) {
            if (!output.length) {
                return {
                    content: `[Line ${index + 1} exceeds ${MAX_TEXT_READ_BYTES / 1024}KB. No source content returned: line-based Read cannot paginate inside this line. Use bounded byte-range or structured extraction via Bash; this is NOT end of file.]`,
                };
            }
            break;
        }
        output.push(line);
        bytes = nextBytes;
    }
    const shownEnd = start + output.length;
    let content = output.join('\n');
    if (shownEnd < lines.length) {
        content += `\n\n[Showing lines ${start + 1}-${shownEnd} of ${lines.length}.${shownEnd < end ? ' (stopped before byte limit; no partial line returned)' : ''} Use offset=${shownEnd + 1} to continue.]`;
    }
    return { content };
}
