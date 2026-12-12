import { generateText } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { describe, expect, it } from 'vitest';
import { SUMMARY_OUTPUT_CAP, summaryOutputLimit, withSummaryOutputCap } from './summary-output-cap';

const reply = {
    content: [{ type: 'text' as const, text: 'ok' }],
    finishReason: { unified: 'stop' as const, raw: 'stop' },
    usage: { inputTokens: { total: 1, noCache: 1, cacheRead: 0, cacheWrite: 0 }, outputTokens: { total: 1, text: 1, reasoning: 0 } },
    warnings: [],
};

describe('summary output cap (Discord: Wakkana)', () => {
    it('caps at the model limit when that is lower, and skips an unknown one', () => {
        expect(summaryOutputLimit(4096)).toBe(4096);
        expect(summaryOutputLimit(128_000)).toBe(SUMMARY_OUTPUT_CAP);
        expect(summaryOutputLimit(undefined)).toBeUndefined();
        expect(summaryOutputLimit(0)).toBeUndefined();
        expect(summaryOutputLimit(Number.NaN)).toBeUndefined();
    });

    it('sends maxOutputTokens on a summary call that sets none', async () => {
        const seen: (number | undefined)[] = [];
        const model = new MockLanguageModelV3({
            doGenerate: async opts => {
                seen.push(opts.maxOutputTokens);
                return reply as never;
            },
        });
        await generateText({ model: withSummaryOutputCap(model, 64_000), prompt: 'x' });
        await generateText({ model: withSummaryOutputCap(model, 64_000), prompt: 'x', maxOutputTokens: 100 });
        await generateText({ model: withSummaryOutputCap(model, undefined), prompt: 'x' });
        expect(seen).toEqual([SUMMARY_OUTPUT_CAP, 100, undefined]);
    });
});
