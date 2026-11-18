import { describe, expect, it } from 'vitest';
import { GENERATION_RETRY_MAX, GENERATION_RETRY_TOTAL_MAX, GenerationRetryBudget } from './generationRetryBudget';

describe('GenerationRetryBudget', () => {
    it('gives up after GENERATION_RETRY_MAX failures in a row', () => {
        const budget = new GenerationRetryBudget();
        for (let i = 1; i < GENERATION_RETRY_MAX; i++) expect(budget.fail()).toBe(true);
        expect(budget.fail()).toBe(false);
    });

    it('backs off exponentially within a streak, capped at 30s', () => {
        const budget = new GenerationRetryBudget();
        const delays: number[] = [];
        for (let i = 0; i < 7; i++) {
            budget.fail();
            delays.push(budget.backoffMs());
        }
        expect(delays).toEqual([1000, 2000, 4000, 8000, 16000, 30000, 30000]);
    });

    it('a failure after persisted progress starts a new streak', () => {
        // A long agentic turn: a dropped stream every so often, each after real work.
        const budget = new GenerationRetryBudget();
        for (let i = 0; i < 10; i++) {
            expect(budget.fail()).toBe(true);
            expect(budget.backoffMs()).toBe(1000);
            budget.progressed();
        }
        expect(budget.failures).toBe(10);
    });

    it('caps all failures in one turn even when each attempt made progress', () => {
        const budget = new GenerationRetryBudget();
        let retried = 0;
        while (budget.fail()) {
            budget.progressed();
            retried++;
        }
        expect(retried).toBe(GENERATION_RETRY_TOTAL_MAX - 1);
    });
});
