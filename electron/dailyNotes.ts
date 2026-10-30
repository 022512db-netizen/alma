/**
 * A daily note is an append-only log, and the whole of today's and
 * yesterday's went into the first message of every thread: a busy day's notes
 * reached ~50K tokens (Discord: Margma). Only the newest part goes in now,
 * cut at a line boundary, with a pointer to the file for the rest.
 */
export const DAILY_NOTE_MAX_CHARS = { Today: 12000, Yesterday: 6000 } as const;

export function tailOfDailyNote(content: string, maxChars: number, filePath: string): string {
    if (content.length <= maxChars) return content;
    let tail = content.slice(content.length - maxChars);
    const newline = tail.indexOf('\n');
    if (newline >= 0 && newline < tail.length - 1) tail = tail.slice(newline + 1);
    const dropped = content.length - tail.length;
    return `[Earlier entries (${dropped} characters) are left out; read ${filePath} if you need them, and move anything worth keeping into MEMORY.md.]\n${tail}`;
}
