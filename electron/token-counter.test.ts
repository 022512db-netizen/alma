import { describe, expect, it } from 'vitest';
import type { UIMessage } from 'ai';
import { estimateMessageTokens, estimateTokensFromText } from './token-counter';

describe('estimateMessageTokens binary payloads', () => {
    it('prices a base64 image at image-cost, not chars/4', () => {
        // Regression: a Read of a screenshot serialized to ~5M chars; the old
        // estimate priced it at ~1.25M tokens (providers charge ~1-2k for an
        // image), pushing a 1M-window thread to a 393% estimate and
        // re-triggering auto-compaction on EVERY send.
        const msg: UIMessage = {
            id: 'm1',
            role: 'assistant',
            parts: [
                {
                    type: 'tool-Read',
                    state: 'done',
                    toolCallId: 't1',
                    input: { file_path: '/tmp/shot.png' },
                    output: { is_image: true, mime_type: 'image/png', image_base64: 'iVBORw0KGgoAAAANSUhEUg'.repeat(200_000) },
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                } as any,
            ],
        };
        const est = estimateMessageTokens(msg);
        expect(est).toBeGreaterThan(1_000); // the image still costs something
        expect(est).toBeLessThan(4_000); // but nowhere near chars/4 (~1.1M)
    });

    it('leaves ordinary text results untouched', () => {
        const text = 'const x = 1;\n'.repeat(500);
        const msg: UIMessage = {
            id: 'm2',
            role: 'assistant',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            parts: [{ type: 'tool-Read', state: 'done', toolCallId: 't2', input: {}, output: { content: text } } as any],
        };
        const est = estimateMessageTokens(msg);
        const direct = estimateTokensFromText(text);
        expect(est).toBeGreaterThan(direct * 0.8);
        expect(est).toBeLessThan(direct * 1.5);
    });

    it('does not misprice a long non-base64 "data" field', () => {
        // "data" is a generic key: only base64-looking values get the placeholder.
        const prose = 'The quick brown fox jumps over the lazy dog. '.repeat(200);
        const msg: UIMessage = {
            id: 'm3',
            role: 'assistant',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            parts: [{ type: 'tool-X', state: 'done', toolCallId: 't3', input: {}, output: { data: prose } } as any],
        };
        const est = estimateMessageTokens(msg);
        expect(est).toBeGreaterThan(estimateTokensFromText(prose) * 0.8);
    });
});

describe('estimateMessageTokens failed tool calls', () => {
    it('counts rawInput and errorText of an output-error part', () => {
        // Regression: a 130-step turn whose every Bash call failed input
        // validation persisted as output-error parts with only rawInput +
        // errorText. Those still go on the wire (420k tokens measured), but
        // the estimate saw ~1k tokens, so pre-send auto-compaction never ran.
        const command = 'echo ' + 'T'.repeat(6_000);
        const errorText = 'AI_InvalidToolInputError: Invalid input for tool Bash: ' + 'T'.repeat(6_000);
        const msg: UIMessage = {
            id: 'm4',
            role: 'assistant',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            parts: [{ type: 'tool-Bash', state: 'output-error', toolCallId: 't4', rawInput: { command }, errorText } as any],
        };
        const est = estimateMessageTokens(msg);
        const direct = estimateTokensFromText(command) + estimateTokensFromText(errorText);
        expect(est).toBeGreaterThan(direct * 0.8);
        expect(est).toBeLessThan(direct * 1.5);
    });
});
