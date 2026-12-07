import { describe, expect, it } from 'vitest';
import { addThinkingDisabled } from './aux-thinking-off';

describe('addThinkingDisabled (Discord: Bmj0yp)', () => {
    it('turns thinking off for a tool-model call', () => {
        expect(addThinkingDisabled({}, 'opencode-go')).toEqual({ providerOptions: { 'opencode-go': { thinking: { type: 'disabled' } } } });
        expect(addThinkingDisabled({ providerOptions: { 'opencode-go': { reasoningEffort: 'low' }, openai: { store: false } } }, 'opencode-go')).toEqual({
            providerOptions: { 'opencode-go': { reasoningEffort: 'low', thinking: { type: 'disabled' } }, openai: { store: false } },
        });
    });

    it("keeps a caller's own thinking choice", () => {
        const params = { providerOptions: { 'opencode-go': { thinking: { type: 'enabled' }, reasoningEffort: 'high' } } };
        expect(addThinkingDisabled(params, 'opencode-go')).toBe(params);
    });
});
