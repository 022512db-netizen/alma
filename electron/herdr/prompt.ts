/**
 * A yes/no permission question on an agent's screen (Claude Code's "Do you
 * want to proceed? ❯ 1. Yes … 3. No"), for a push the phone can answer
 * from the lock screen. The phone does the real parsing; this only decides
 * whether the push gets Allow/Deny buttons and what screen it was made on,
 * so the phone can check the question is still there before it answers.
 */
export interface HerdrPermissionPrompt {
    question: string;
    /** The bottom of the screen the question was read from. */
    screen: string;
}

/** Bytes: the whole push must stay under APNs' 4 KiB. */
const SCREEN_MAX = 1_500;
const OPTION = /^(?:❯\s*)?(\d+)\.\s+(.*)$/;

/** Text between a box's side borders, without a side panel past a `│`. */
function inner(line: string): string {
    return line.replace(/^\s*│/, '').split('│')[0].trim();
}

export function permissionPrompt(screen: string): HerdrPermissionPrompt | null {
    const lines = screen.split(/\r?\n/).map(l => l.replace(/\s+$/, ''));
    while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
    const rows = lines.map(inner);
    const yes = rows.findIndex(r => OPTION.exec(r)?.[1] === '1' && /^Yes\b/.test(OPTION.exec(r)?.[2] ?? ''));
    if (yes <= 0) return null;
    let no = -1;
    for (let i = yes + 1; i < rows.length; i++) {
        const m = OPTION.exec(rows[i]);
        if (!m) break;
        if (/^No\b/.test(m[2])) no = i;
    }
    if (no < 0) return null;
    const question = rows[yes - 1];
    if (!question) return null;
    // As much above the question as fits; the question itself must.
    const fits = (from: number) => Buffer.byteLength(lines.slice(from).join('\n'), 'utf8') <= SCREEN_MAX;
    let from = Math.max(0, yes - 20);
    while (from < yes - 1 && !fits(from)) from++;
    return fits(from) ? { question, screen: lines.slice(from).join('\n') } : null;
}
