import { describe, expect, it } from 'vitest';
import type { LanguageModelV4Prompt } from '@ai-sdk/provider';
import { createAnthropic } from '@ai-sdk/anthropic';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';

import { withUniversalMultimodalInput } from './multimodal-input';
import { replaysReasoningAsText, stripAssistantReasoning } from './reasoning-replay';

const THOUGHT = 'Let me think step by step about the secret plan.';

const history: LanguageModelV4Prompt = [
    { role: 'user', content: [{ type: 'text', text: 'hi' }] },
    {
        role: 'assistant',
        content: [
            { type: 'reasoning', text: THOUGHT },
            { type: 'text', text: 'Hello!' },
        ],
    },
    // A step that only thought: nothing visible is left to replay.
    { role: 'assistant', content: [{ type: 'reasoning', text: THOUGHT }] },
    { role: 'user', content: [{ type: 'text', text: 'again' }] },
];

/** The JSON body a Chat Completions model sends for `history`. */
async function chatBody(modelId: string): Promise<Record<string, any>> {
    let body: Record<string, any> = {};
    const provider = createOpenAICompatible({
        name: 'opencode-zen',
        baseURL: 'https://gateway.invalid/v1',
        apiKey: 'k',
        fetch: async (_input, init) => {
            body = JSON.parse(String(init?.body));
            throw new Error('captured');
        },
    });
    const model = withUniversalMultimodalInput(provider(modelId));
    await expect(model.doGenerate({ prompt: history } as never)).rejects.toThrow();
    return body;
}

describe('reasoning replay to Claude over Chat Completions (Discord: 琪露诺)', () => {
    it('sends no reasoning_content to a Claude model on an OpenAI-compatible gateway', async () => {
        const body = await chatBody('claude-opus-5-5');
        expect(JSON.stringify(body)).not.toContain(THOUGHT);
        expect(body.messages.map((m: { role: string }) => m.role)).toEqual(['user', 'assistant', 'user']);
        expect(body.messages[1]).toMatchObject({ role: 'assistant', content: 'Hello!' });
        expect(body.messages[1].reasoning_content).toBeUndefined();
    });

    it('still replays reasoning_content to models that want it back (DeepSeek, Kimi …)', async () => {
        const body = await chatBody('deepseek-v4.1-flash');
        expect(body.messages[1].reasoning_content).toBe(THOUGHT);
    });

    it('leaves Claude on the native Anthropic SDK alone (signed thinking only)', () => {
        const anthropic = createAnthropic({ apiKey: 'k', baseURL: 'https://gateway.invalid/v1' });
        expect(replaysReasoningAsText(anthropic('claude-opus-5-5'))).toBe(false);
    });

    it('returns the same prompt when there is nothing to strip', () => {
        const prompt: LanguageModelV4Prompt = [{ role: 'assistant', content: [{ type: 'text', text: 'ok' }] }];
        expect(stripAssistantReasoning(prompt)).toBe(prompt);
    });
});
