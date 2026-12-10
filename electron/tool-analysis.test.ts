import { describe, expect, it, vi } from 'vitest';

vi.mock('ai', () => ({ generateText: vi.fn() }));
vi.mock('./tool-model', () => ({ getEffectiveToolModel: vi.fn() }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
vi.mock('./tools/chromeRelayManager', () => ({ chromeRelayManager: { isConnected: () => false } }));

import { generateText } from 'ai';
import { getAIModelByProviderId } from './ai-model';
import { parseModelString } from './model-utils';
import { analyzeToolsForMessage, buildToolAnalysisUserPrompt, parseToolAnalysisPayload, TOOL_ANALYSIS_MESSAGE_MAX_CHARS } from './tool-analysis';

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
        // The picks ask for the tool model's least reasoning (X: @Xezn_w).
        expect(getAIModelByProviderId).toHaveBeenLastCalledWith('provider', 'model', { minimalReasoning: true });
    });
});

describe('tool analysis prompt bounding (pasted content)', () => {
    it('never ships a giant paste to the tool model', () => {
        const paste = `翻译一下\n${'Lorem ipsum dolor sit amet. '.repeat(5000)}`;
        const prompt = buildToolAnalysisUserPrompt(paste);
        expect(prompt.length).toBeLessThan(TOOL_ANALYSIS_MESSAGE_MAX_CHARS + 200);
        expect(prompt).toContain('翻译一下');
        expect(prompt).toMatch(/characters omitted/);
    });

    it('bounds the message in the context variant too', () => {
        const prompt = buildToolAnalysisUserPrompt('z'.repeat(100_000), [{ role: 'assistant', text: 'earlier reply' }]);
        expect(prompt).toContain('earlier reply');
        expect(prompt.length).toBeLessThan(TOOL_ANALYSIS_MESSAGE_MAX_CHARS + 400);
    });

    it('tells the router that excerpted/attached content is available to the assistant', async () => {
        vi.mocked(parseModelString).mockReturnValueOnce({ providerId: 'provider', modelId: 'model' });
        vi.mocked(getAIModelByProviderId).mockResolvedValueOnce({ specificationVersion: 'v4' } as never);
        vi.mocked(generateText).mockResolvedValueOnce({ text: '{"tools":[]}', content: [], usage: { inputTokens: 1, outputTokens: 1 } } as never);

        await analyzeToolsForMessage(
            '翻译一下\n\n[Attached text "message.txt" (text/plain), 9000 characters:]\n…',
            undefined,
            undefined,
            undefined,
            'provider:model'
        );
        const call = vi.mocked(generateText).mock.calls.at(-1)?.[0] as { instructions: string; prompt: string };
        expect(call.instructions).toMatch(/Pasted and attached content/);
        expect(call.instructions).toMatch(/Never conclude that content the user refers to/);
        expect(call.prompt).toContain('[Attached text "message.txt"');
    });
});
