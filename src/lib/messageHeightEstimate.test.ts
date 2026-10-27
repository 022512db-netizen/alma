import { describe, expect, it } from 'vitest';
import type { ChatMessage } from '@/types/chat';
import { estimateMessageHeight, estimateMessageHeights, estimateTextHeight } from './messageHeightEstimate';

type Part = Record<string, unknown>;

function msg(role: 'user' | 'assistant', parts: Part[], id = 'm'): ChatMessage {
    return { id, threadId: 't', message: { id, role, parts } as unknown as ChatMessage['message'], timestamp: '', createdAt: '', updatedAt: '' } as ChatMessage;
}

function code(lines: number) {
    return Array.from({ length: lines }, (_, i) => `  const v${i} = await fetchSomething(${i}, { retries: 3, label: "item-${i}" });`).join('\n');
}

const paragraph = 'Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore. '.repeat(4);

// Heights measured in a 1000px-wide list for these shapes (perf harness):
// short user prompt 77px, user prompt + screenshot 551px, tool-heavy reply
// with 180 lines of fenced code 4011px. Estimates only need the right order
// of magnitude; these bounds keep them from drifting back toward one flat
// number for every row.
describe('estimateMessageHeight', () => {
    it('keeps a short user prompt small', () => {
        const h = estimateMessageHeight(msg('user', [{ type: 'text', text: 'Please fix the bug in section 3.' }]));
        expect(h).toBeGreaterThanOrEqual(48);
        expect(h).toBeLessThan(160);
    });

    it('adds room for an attached image', () => {
        const h = estimateMessageHeight(
            msg('user', [
                { type: 'text', text: 'see screenshot' },
                { type: 'file', mediaType: 'image/png', url: 'data:' },
            ])
        );
        expect(h).toBeGreaterThan(300);
        expect(h).toBeLessThan(1100);
    });

    it('sizes a tool-heavy reply with long code blocks near its rendered height', () => {
        const parts: Part[] = [{ type: 'step-start' }, { type: 'text', text: 'Let me investigate.' }];
        for (let t = 0; t < 6; t++) {
            parts.push({ type: 'tool-Bash', toolCallId: `c${t}`, state: 'output-available', input: { command: 'ls' }, output: { stdout: code(150) } });
            parts.push({ type: 'step-start' });
        }
        parts.push({
            type: 'text',
            text: `${[paragraph, paragraph, paragraph, paragraph].join('\n\n')}\n\n\`\`\`ts\n${code(120)}\n\`\`\`\n\n${paragraph}\n\n${paragraph}\n\n\`\`\`python\n${code(60)}\n\`\`\`\n`,
        });
        const h = estimateMessageHeight(msg('assistant', parts));
        expect(h).toBeGreaterThan(4011 / 2);
        expect(h).toBeLessThan(4011 * 2);
    });

    it('counts a run of tool calls as one folded row, not one row per call', () => {
        const one = estimateMessageHeight(msg('assistant', [{ type: 'tool-Read', toolCallId: 'a' }]));
        const many = estimateMessageHeight(
            msg('assistant', [
                { type: 'tool-Read', toolCallId: 'a' },
                { type: 'step-start' },
                { type: 'tool-Read', toolCallId: 'b' },
                { type: 'dynamic-tool', toolCallId: 'c' },
            ])
        );
        expect(many).toBe(one);
    });

    it('treats an unterminated fence as code and tolerates malformed messages', () => {
        expect(estimateTextHeight(`\`\`\`ts\n${code(50)}`)).toBeGreaterThanOrEqual(50 * 20);
        expect(estimateMessageHeight({ id: 'x', message: undefined } as unknown as ChatMessage)).toBeGreaterThanOrEqual(48);
        expect(estimateMessageHeight(msg('assistant', [{ type: 'text', text: 'x\n'.repeat(1_000_000) }]))).toBeLessThanOrEqual(30_000);
    });

    it('returns one estimate per message, in order', () => {
        const list = [msg('user', [{ type: 'text', text: 'hi' }], 'a'), msg('assistant', [{ type: 'text', text: `\`\`\`\n${code(100)}\n\`\`\`` }], 'b')];
        const estimates = estimateMessageHeights(list);
        expect(estimates).toHaveLength(2);
        expect(estimates[1]).toBeGreaterThan(estimates[0]);
    });
});
