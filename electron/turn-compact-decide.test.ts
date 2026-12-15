import { describe, expect, it } from 'vitest';
import { decideTurnStartCompactionInNode, isCrossModelFamily, modelTokenizerFamily } from './turn-compact-decide';

describe('turn-compact-decide cross-model and anti-thrash', () => {
    it('classifies tokenizer families and detects cross-family switches', () => {
        expect(modelTokenizerFamily('google:gemini-2.5-pro')).toBe('gemini');
        expect(modelTokenizerFamily('anthropic:claude-opus-4-6')).toBe('claude');
        expect(modelTokenizerFamily('openai:gpt-5.2')).toBe('openai');
        expect(isCrossModelFamily('google:gemini-2.5-pro', 'anthropic:claude-opus-4-6')).toBe(true);
        expect(isCrossModelFamily('anthropic:claude-sonnet-4-5', 'anthropic:claude-opus-4-6')).toBe(false);
        expect(isCrossModelFamily('custom:foo', 'anthropic:claude-opus-4-6')).toBe(false);
    });

    it('uses heuristic estimate and resets wireRatio on cross-family switch (Discord: iamguantik)', () => {
        const bigCJK = '日志记录检查上下文压缩'.repeat(136_000);
        const decision = decideTurnStartCompactionInNode({
            threadId: 'th-cross',
            rows: [
                { id: 'th--u1', uiId: 'u1', role: 'user', metadata: {} },
                { id: 'th--a1', uiId: 'a1', role: 'assistant', metadata: { usage: { inputTokens: 500_000, outputTokens: 10_000 } } },
                { id: 'th--u2', uiId: 'u2', role: 'user', metadata: {} },
            ],
            messages: [
                { id: 'u1', role: 'user', parts: [{ type: 'text', text: bigCJK }] },
                { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'ok' }] },
                { id: 'u2', role: 'user', parts: [{ type: 'text', text: '继续' }] },
            ],
            systemPrompt: 'You are helpful.',
            toolDefinitionTokens: 5_000,
            fixedOverheadTokens: 5_010,
            contextWindow: 1_000_000,
            threshold: 70,
            configuredKeepRecentMessages: 1,
            wireRatio: 0.68,
            thrash: null,
            crossModelFamily: true,
        });
        expect(decision.shouldCompact).toBe(true);
        expect(decision.wireRatio).toBe(1);
        expect(decision.rememberWireRatio).toBe(false);
    });

    it('suspends auto-compact when verify sees post-compaction usage still >= threshold', () => {
        const decision = decideTurnStartCompactionInNode({
            threadId: 'th-thrash',
            rows: [
                { id: 'th--u1', uiId: 'u1', role: 'user', metadata: {} },
                { id: 'th--a1', uiId: 'a1', role: 'assistant', metadata: { usage: { inputTokens: 760_000, outputTokens: 5_000 } } },
                { id: 'th--u2', uiId: 'u2', role: 'user', metadata: {} },
            ],
            messages: [
                { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'a'.repeat(100) }] },
                { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'b'.repeat(100) }] },
                { id: 'u2', role: 'user', parts: [{ type: 'text', text: 'c' }] },
            ],
            systemPrompt: 'sys',
            toolDefinitionTokens: 1_000,
            fixedOverheadTokens: 1_000,
            contextWindow: 1_000_000,
            threshold: 70,
            configuredKeepRecentMessages: 1,
            wireRatio: 1,
            thrash: 'verify',
        });
        expect(decision.shouldCompact).toBe(false);
        expect(decision.thrash).toBe('suspended');
    });

    it('does not falsely trigger auto-compaction for 4 large base64 PNG screenshots on a 272k window (Discord: tangcuyu)', () => {
        const bigPngBase64 = 'iVBORw0KGgoAAAANSUhEUg'.repeat(15_000); // ~330k base64 chars (~248KB)
        const bigPngDataUrl = `data:image/png;base64,${bigPngBase64}`;
        const messages = [
            {
                id: 'u1',
                role: 'user' as const,
                parts: [
                    { type: 'text' as const, text: 'Inspect these screenshots' },
                    { type: 'file' as const, mediaType: 'image/png', url: bigPngDataUrl } as never,
                    { type: 'file' as const, mediaType: 'image/png', data: bigPngDataUrl } as never,
                ],
            },
            {
                id: 'a1',
                role: 'assistant' as const,
                parts: [
                    {
                        type: 'tool-Screenshot' as const,
                        toolCallId: 's1',
                        state: 'output-available' as const,
                        input: {},
                        output: { success: true, url: bigPngDataUrl },
                    } as never,
                    {
                        type: 'tool-Read' as const,
                        toolCallId: 's2',
                        state: 'output-available' as const,
                        input: { file_path: '/tmp/shot4.png' },
                        output: { is_image: true, mime_type: 'image/png', image_base64: bigPngBase64 },
                    } as never,
                    { type: 'text' as const, text: 'Looks good.' },
                ],
            },
            {
                id: 'u2',
                role: 'user' as const,
                parts: [{ type: 'text' as const, text: 'Continue.' }],
            },
        ];

        // Heuristic path (no stored usage) must NOT falsely exceed 80% of 272k.
        const heuristic = decideTurnStartCompactionInNode({
            threadId: 'th-tangcuyu-1',
            rows: [
                { id: 'r-u1', uiId: 'u1', role: 'user', metadata: {} },
                { id: 'r-a1', uiId: 'a1', role: 'assistant', metadata: {} },
                { id: 'r-u2', uiId: 'u2', role: 'user', metadata: {} },
            ],
            messages,
            systemPrompt: 'You are helpful.',
            toolDefinitionTokens: 1_500,
            fixedOverheadTokens: 1_510,
            contextWindow: 272_000,
            threshold: 80,
            configuredKeepRecentMessages: 1,
            wireRatio: 1,
            thrash: null,
        });
        expect(heuristic.shouldCompact).toBe(false);

        // Unanchored usage path (Math.max(count, estimatedCurrentCount)) must NOT let
        // bogus base64 char counts override the real 184,318 provider count.
        const unanchored = decideTurnStartCompactionInNode({
            threadId: 'th-tangcuyu-2',
            rows: [
                { id: 'r-u1', uiId: 'u1', role: 'user', metadata: {} },
                { id: 'r-a1', uiId: 'a1', role: 'assistant', metadata: { usage: { inputTokens: 184_000, outputTokens: 318 } } },
                { id: 'r-u2', uiId: 'u2', role: 'user', metadata: {} },
            ],
            messages: [messages[0], messages[2]],
            systemPrompt: 'You are helpful.',
            toolDefinitionTokens: 1_500,
            fixedOverheadTokens: 1_510,
            contextWindow: 272_000,
            threshold: 80,
            configuredKeepRecentMessages: 1,
            wireRatio: 1,
            thrash: null,
        });
        expect(unanchored.shouldCompact).toBe(false);

        // Removing 3 images via "Images in context" (-4,800 tokens) lowers effective
        // count below the 80% threshold (217,600) so auto-compaction does not fire.
        const withExclusions = decideTurnStartCompactionInNode({
            threadId: 'th-tangcuyu-3',
            rows: [
                { id: 'r-u1', uiId: 'u1', role: 'user', metadata: {} },
                { id: 'r-a1', uiId: 'a1', role: 'assistant', metadata: { usage: { inputTokens: 219_000, outputTokens: 500 } } },
                { id: 'r-u2', uiId: 'u2', role: 'user', metadata: {} },
            ],
            messages,
            systemPrompt: 'You are helpful.',
            toolDefinitionTokens: 1_500,
            fixedOverheadTokens: 1_510,
            contextWindow: 272_000,
            threshold: 80,
            configuredKeepRecentMessages: 1,
            wireRatio: 1,
            thrash: null,
            excludedImageTokenDelta: -4_800,
        });
        expect(withExclusions.shouldCompact).toBe(false);
    });
});
