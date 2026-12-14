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
});
