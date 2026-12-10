import { describe, expect, it, vi } from 'vitest';

vi.mock('ai', () => ({ generateText: vi.fn() }));
vi.mock('./tool-model', () => ({ getEffectiveToolModel: vi.fn() }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
vi.mock('./skills/skillsManager', () => ({}));

import { generateText } from 'ai';
import { getAIModelByProviderId } from './ai-model';
import { analyzeSkillsForMessage, type SkillAnalysisProgress } from './skill-analysis';

const skills = [{ id: 'commit', name: 'commit', description: 'Create a git commit' }];

describe('analyzeSkillsForMessage', () => {
    it('bounds the tool-model request and clears the "Analyzing…" status when it fails', async () => {
        vi.mocked(getAIModelByProviderId).mockResolvedValueOnce({ specificationVersion: 'v4' } as never);
        // A stalled endpoint: the request only ends when its abort signal fires.
        vi.mocked(generateText).mockImplementationOnce(
            (opts: { abortSignal?: AbortSignal }) =>
                new Promise((_, reject) => {
                    opts.abortSignal?.addEventListener('abort', () => reject(opts.abortSignal?.reason));
                }) as never
        );

        const progress: SkillAnalysisProgress[] = [];
        const pending = analyzeSkillsForMessage('hi', skills, p => progress.push(p), undefined, 'provider:model');

        await vi.waitFor(() => expect(generateText).toHaveBeenCalled());
        const signal = vi.mocked(generateText).mock.calls[0][0].abortSignal as AbortSignal;
        expect(signal).toBeInstanceOf(AbortSignal);
        // Simulate the timeout firing.
        (signal as unknown as { dispatchEvent(e: Event): void }).dispatchEvent(new Event('abort'));

        await expect(pending).resolves.toEqual({ skillIds: [], reasoning: 'Analysis failed' });
        expect(progress.map(p => p.stage)).toEqual(['analyzing', 'ready']);
        // The picks ask for the tool model's least reasoning (X: @Xezn_w).
        expect(getAIModelByProviderId).toHaveBeenLastCalledWith('provider', 'model', { minimalReasoning: true });
    });
});
