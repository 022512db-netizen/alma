import { describe, expect, it, vi } from 'vitest';

vi.mock('ai', () => ({ generateText: vi.fn() }));
vi.mock('./tool-model', () => ({ getEffectiveToolModel: vi.fn() }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
vi.mock('./tools/chromeRelayManager', () => ({ chromeRelayManager: { isConnected: () => false } }));

import { generateText } from 'ai';
import { getAIModelByProviderId } from './ai-model';
import { parseModelString } from './model-utils';
import { analyzeToolsForMessage, parseToolAnalysisPayload } from './tool-analysis';

vi.mock('./model-utils', () => ({ parseModelString: vi.fn() }));

describe('parseToolAnalysisPayload', () => {
    it('parses the exact JSON shape returned by the tool-model settings probe', () => {
        expect(
            parseToolAnalysisPayload([
                JSON.stringify({
                    tools: ['Bash'],
                    reasoning: 'The user wants to count folders under ~/Downloads.',
                }),
            ])
        ).toEqual({
            tools: ['Bash'],
            reasoning: 'The user wants to count folders under ~/Downloads.',
        });
    });

    it('falls back to provider content or reasoning when final text is empty', () => {
        expect(parseToolAnalysisPayload(['', '```json\n{"tools":["Glob"]}\n```', undefined])).toEqual({ tools: ['Glob'], reasoning: undefined });
        expect(parseToolAnalysisPayload(['', undefined, '{"tools":["Bash"]}'])).toEqual({ tools: ['Bash'], reasoning: undefined });
    });

    it('selects the final complete payload instead of greedily joining objects', () => {
        const response = 'Example: {"tools":[]}\nFinal answer: {"tools":["Bash"]}';
        expect(parseToolAnalysisPayload([response])).toEqual({ tools: ['Bash'], reasoning: undefined });
    });
});

describe('analyzeToolsForMessage', () => {
    it('accepts Bash from a provider reasoning/content channel instead of reporting selected tools: none', async () => {
        vi.mocked(parseModelString).mockReturnValueOnce({ providerId: 'provider', modelId: 'model' });
        vi.mocked(getAIModelByProviderId).mockResolvedValueOnce({ specificationVersion: 'v4' } as never);
        vi.mocked(generateText).mockResolvedValueOnce({
            text: '',
            content: [{ type: 'reasoning', text: '{"tools":["bash"],"reasoning":"filesystem access"}' }],
            reasoningText: undefined,
            usage: { inputTokens: 10, outputTokens: 5 },
        } as never);

        await expect(analyzeToolsForMessage('~/Downloads 下有多少文件夹', undefined, undefined, undefined, 'provider:model')).resolves.toMatchObject({
            tools: ['Bash'],
            reasoning: 'filesystem access',
        });
    });
});
