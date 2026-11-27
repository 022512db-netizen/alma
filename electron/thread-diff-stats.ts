/**
 * The +N / -N a thread's Edit and Write calls made (GET
 * /api/threads/:threadId/diff-stats; server-go/internal/threadshttp mirrors
 * it).
 *
 * Counted per file, as a net change, so rewriting a file does not count it
 * again (Discord: tangcuyu "修改计数…为什么感觉一直在增加"):
 * - a file the thread wrote whole is counted once, by its final content: a
 *   later Write replaces it, and Edits are applied to it (as file-writes
 *   tracks it), never added on top;
 * - an Edit to a file the thread never wrote whole counts the lines it
 *   actually added and removed (a line diff of old_string and new_string),
 *   not the difference in line counts.
 */

/** Cache rows written under this suffix; rows from the old count never match. */
export const DIFF_STATS_CACHE_VERSION = '#net';

const lines = (s: string): string[] => (s === '' ? [] : s.split('\n'));

/** Above this many cells the middle of a diff matches lines as a multiset. */
const LCS_MAX_CELLS = 4_000_000;

/**
 * The lines a line diff of a → b adds and removes: common head and tail
 * trimmed, then the longest common subsequence (its length does not depend
 * on the algorithm, so Go agrees).
 */
export function lineDiffCounts(a: string, b: string): { added: number; removed: number } {
    const x = lines(a);
    const y = lines(b);
    let s = 0;
    while (s < x.length && s < y.length && x[s] === y[s]) s++;
    let ex = x.length;
    let ey = y.length;
    while (ex > s && ey > s && x[ex - 1] === y[ey - 1]) {
        ex--;
        ey--;
    }
    const n = ex - s;
    const m = ey - s;
    let common = 0;
    if (n > 0 && m > 0) {
        if (n * m <= LCS_MAX_CELLS) {
            let prev = new Int32Array(m + 1);
            let cur = new Int32Array(m + 1);
            for (let i = 1; i <= n; i++) {
                const xi = x[s + i - 1];
                for (let j = 1; j <= m; j++) {
                    cur[j] = xi === y[s + j - 1] ? prev[j - 1] + 1 : Math.max(prev[j], cur[j - 1]);
                }
                [prev, cur] = [cur, prev];
            }
            common = prev[m];
        } else {
            const left = new Map<string, number>();
            for (let i = s; i < ex; i++) left.set(x[i], (left.get(x[i]) ?? 0) + 1);
            for (let j = s; j < ey; j++) {
                const k = left.get(y[j]) ?? 0;
                if (k > 0) {
                    left.set(y[j], k - 1);
                    common++;
                }
            }
        }
    }
    return { added: m - common, removed: n - common };
}

export function computeThreadDiffStats(messages: Array<{ message: any }>): { additions: number; deletions: number; filesChanged: number } {
    let additions = 0;
    let deletions = 0;
    const filesChanged = new Set<string>();
    // Files the thread wrote whole → their content now.
    const written = new Map<string, string>();

    for (const message of messages) {
        const uiMessage = message.message;
        if (!uiMessage || !uiMessage.parts) continue;
        for (const part of uiMessage.parts) {
            const toolPart = part as any;
            const isDone = toolPart.state === 'done' || toolPart.state === 'output-available';
            if (part.type === 'tool-Write' && isDone && toolPart.input?.file_path && toolPart.input?.content) {
                written.set(toolPart.input.file_path, toolPart.input.content);
                filesChanged.add(toolPart.input.file_path);
            }
            if (
                part.type === 'tool-Edit' &&
                isDone &&
                toolPart.input?.file_path &&
                toolPart.input?.old_string !== undefined &&
                toolPart.input?.new_string !== undefined
            ) {
                const filePath = toolPart.input.file_path;
                const oldString = toolPart.input.old_string;
                const newString = toolPart.input.new_string;
                const content = written.get(filePath);
                if (content !== undefined) {
                    const replaceAll = toolPart.input.replace_all ?? false;
                    written.set(filePath, replaceAll ? content.split(oldString).join(newString) : content.replace(oldString, newString));
                } else {
                    const d = lineDiffCounts(oldString, newString);
                    additions += d.added;
                    deletions += d.removed;
                }
                filesChanged.add(filePath);
            }
        }
    }
    for (const content of written.values()) additions += lines(content).length;
    return { additions, deletions, filesChanged: filesChanged.size };
}
