import { describe, expect, it } from 'vitest';
import { inferReasoningLevels } from './reasoning-levels';

describe('inferReasoningLevels', () => {
    it('offers max (not ultra) for the gpt-5.6 / gpt-6 family, with or without a vendor prefix', () => {
        for (const id of ['gpt-5.6', 'gpt-5.6-terra', 'GPT-5.6-Sol', 'openai/gpt-5.6-luna', 'gpt-6-astra', 'gpt-6', 'gpt-5.10']) {
            expect(inferReasoningLevels(id)).toEqual(['low', 'medium', 'high', 'xhigh', 'max']);
        }
    });

    it('leaves older and unrelated models on the default scale', () => {
        for (const id of ['gpt-5.5', 'gpt-5', 'gpt-5.1-codex', 'gpt-4o', 'o3', 'claude-opus-4-5', 'my-gpt-6-clone', '', null]) {
            expect(inferReasoningLevels(id as string | null)).toBeUndefined();
        }
    });
});
