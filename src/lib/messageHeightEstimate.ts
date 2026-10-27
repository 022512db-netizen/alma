import type { ChatMessage } from '@/types/chat';

/**
 * Rough pixel height of a message row, before it has been measured.
 *
 * Virtuoso seeds its size tree from these estimates when a thread mounts. If
 * it gets none, it renders item 0 as a "probe" and uses that one height for
 * every row it has not measured yet. Item 0 is usually a short user prompt
 * (~77px), so opening a long thread at the bottom makes it think about 26 rows
 * fit in viewport + overscan. It then mounts all of them in one synchronous
 * pass: markdown, tool cards and shiki highlighting for every code block. On
 * real tool-heavy threads that pass took about a second, and it threw away all
 * but the last row once the real heights came in.
 *
 * The estimates do not have to be precise. They only have to be the right
 * order of magnitude, so the first range holds a handful of rows instead of
 * dozens. Virtuoso replaces each one with the real height once the row is
 * measured.
 */

const ROW_CHROME_PX = 40; // row padding + card padding
const ASSISTANT_CHROME_PX = 70; // + action/footer area under assistant replies
const PROSE_LINE_PX = 24;
const PROSE_CHARS_PER_LINE = 100;
const PARAGRAPH_GAP_PX = 16;
const CODE_LINE_PX = 20;
const CODE_BLOCK_CHROME_PX = 56; // header bar + padding
const COLLAPSED_ROW_PX = 40; // a folded tool run / reasoning row
const IMAGE_PX = 420;
const FILE_CHIP_PX = 56;
const MIN_PX = 48;
const MAX_PX = 30_000;

const FENCE_RE = /^\s*(```|~~~)/;

export function estimateTextHeight(text: string): number {
    if (!text) return 0;
    let height = 0;
    let inCode = false;
    let codeLines = 0;
    let paragraphChars = 0;
    const flushParagraph = () => {
        if (paragraphChars > 0) height += Math.ceil(paragraphChars / PROSE_CHARS_PER_LINE) * PROSE_LINE_PX + PARAGRAPH_GAP_PX;
        paragraphChars = 0;
    };
    for (const line of text.split('\n')) {
        if (FENCE_RE.test(line)) {
            if (inCode) {
                height += CODE_BLOCK_CHROME_PX + codeLines * CODE_LINE_PX;
                codeLines = 0;
            } else {
                flushParagraph();
            }
            inCode = !inCode;
            continue;
        }
        if (inCode) {
            codeLines++;
        } else if (line.trim() === '') {
            flushParagraph();
        } else {
            // Each source line is at least one rendered line (lists, headings).
            paragraphChars += Math.max(line.length, PROSE_CHARS_PER_LINE / 2);
        }
    }
    // An unterminated fence still renders as a code block.
    if (inCode) height += CODE_BLOCK_CHROME_PX + codeLines * CODE_LINE_PX;
    flushParagraph();
    return height;
}

function isToolPart(type: string): boolean {
    return type.startsWith('tool-') || type === 'dynamic-tool';
}

export function estimateMessageHeight(message: ChatMessage): number {
    const ui = message.message as { role?: string; parts?: Array<{ type?: string; text?: string; mediaType?: string }> } | undefined;
    const parts = Array.isArray(ui?.parts) ? ui.parts : [];
    let height = ROW_CHROME_PX + (ui?.role === 'assistant' ? ASSISTANT_CHROME_PX : 0);
    // Consecutive tool calls (and the step-starts between them) fold into one
    // activity row, so count runs, not calls.
    let inToolRun = false;
    for (const part of parts) {
        const type = typeof part?.type === 'string' ? part.type : '';
        if (type === 'step-start') continue;
        if (isToolPart(type)) {
            if (!inToolRun) height += COLLAPSED_ROW_PX;
            inToolRun = true;
            continue;
        }
        inToolRun = false;
        if (type === 'text') {
            height += estimateTextHeight(typeof part.text === 'string' ? part.text : '');
        } else if (type === 'reasoning') {
            height += COLLAPSED_ROW_PX;
        } else if (type === 'file') {
            height += typeof part.mediaType === 'string' && part.mediaType.startsWith('image/') ? IMAGE_PX : FILE_CHIP_PX;
        }
    }
    return Math.min(MAX_PX, Math.max(MIN_PX, Math.round(height)));
}

export function estimateMessageHeights(messages: readonly ChatMessage[]): number[] {
    return messages.map(estimateMessageHeight);
}
