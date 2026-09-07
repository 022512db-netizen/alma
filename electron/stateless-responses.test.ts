import { describe, expect, it } from 'vitest';
import { createOpenAI } from '@ai-sdk/openai';
import type { ModelMessage } from 'ai';
import { getStatelessResponseProviderKeys, stripUnpersistedResponseItemIds } from './stateless-responses';

type TestPart = {
    providerOptions?: Record<string, Record<string, unknown>>;
    providerMetadata?: Record<string, Record<string, unknown>>;
};

type CapturedRequestBody = {
    store?: boolean;
    input?: unknown[];
};

describe('stateless Responses replay', () => {
    it('removes unpersisted item IDs from replayable assistant parts without mutating history', () => {
        const messages = [
            { role: 'user', content: [{ type: 'text', text: 'round one' }] },
            {
                role: 'assistant',
                content: [
                    {
                        type: 'text',
                        text: 'answer one',
                        providerOptions: { openai: { itemId: 'msg_unpersisted', phase: 'final_answer' } },
                    },
                    {
                        type: 'tool-call',
                        toolCallId: 'call_local',
                        toolName: 'example',
                        input: {},
                        providerMetadata: { openai: { itemId: 'fc_unpersisted', namespace: 'test' } },
                    },
                    {
                        type: 'reasoning',
                        text: 'summary',
                        providerOptions: {
                            openai: { itemId: 'rs_encrypted', reasoningEncryptedContent: 'encrypted' },
                        },
                    },
                ],
            },
        ] as ModelMessage[];

        const sanitized = stripUnpersistedResponseItemIds(messages, ['openai']);

        expect(sanitized).not.toBe(messages);
        expect((messages[1].content[0] as TestPart).providerOptions?.openai.itemId).toBe('msg_unpersisted');
        expect((sanitized[1].content[0] as TestPart).providerOptions?.openai).toEqual({ phase: 'final_answer' });
        expect((sanitized[1].content[1] as TestPart).providerMetadata?.openai).toEqual({ namespace: 'test' });
        expect((sanitized[1].content[2] as TestPart).providerOptions?.openai).toEqual({
            itemId: 'rs_encrypted',
            reasoningEncryptedContent: 'encrypted',
        });
    });

    it('emits a complete id-free second-round message when store is false', async () => {
        let capturedBody: CapturedRequestBody = {};
        let requestCount = 0;
        const openai = createOpenAI({
            apiKey: 'test',
            fetch: async (_input, init) => {
                requestCount++;
                if (requestCount === 1) {
                    return new Response(
                        JSON.stringify({
                            id: 'resp_round_one',
                            created_at: 1,
                            model: 'gpt-6-astra',
                            error: null,
                            output: [
                                {
                                    type: 'message',
                                    role: 'assistant',
                                    id: 'msg_unpersisted',
                                    phase: 'final_answer',
                                    content: [{ type: 'output_text', text: 'answer one', logprobs: null, annotations: [] }],
                                },
                            ],
                            usage: {
                                input_tokens: 1,
                                input_tokens_details: { cached_tokens: 0 },
                                output_tokens: 1,
                                output_tokens_details: { reasoning_tokens: 0 },
                            },
                        }),
                        { status: 200, headers: { 'content-type': 'application/json' } }
                    );
                }
                capturedBody = JSON.parse(String(init?.body)) as CapturedRequestBody;
                throw new Error('request captured');
            },
        });
        const model = openai.responses('gpt-6-astra');
        const providerOptions = { openai: { store: false } };
        const firstResult = await model.doGenerate({
            prompt: [{ role: 'user', content: [{ type: 'text', text: 'round one' }] }],
            providerOptions,
        });
        const messages = stripUnpersistedResponseItemIds(
            [
                { role: 'user', content: [{ type: 'text', text: 'round one' }] },
                {
                    role: 'assistant',
                    content: firstResult.content,
                },
                { role: 'user', content: [{ type: 'text', text: 'round two' }] },
            ] as ModelMessage[],
            ['openai']
        );

        await expect(
            model.doGenerate({
                prompt: messages as Parameters<typeof model.doGenerate>[0]['prompt'],
                providerOptions,
            })
        ).rejects.toThrow('request captured');

        expect((firstResult.content[0] as TestPart).providerMetadata?.openai.itemId).toBe('msg_unpersisted');
        expect(capturedBody.store).toBe(false);
        expect(capturedBody.input).toContainEqual({
            role: 'assistant',
            content: [{ type: 'output_text', text: 'answer one' }],
        });
        expect(JSON.stringify(capturedBody.input)).not.toContain('item_reference');
        expect(JSON.stringify(capturedBody.input)).not.toContain('msg_unpersisted');
    });

    it('derives sanitizer namespaces from the final request options', () => {
        expect(
            getStatelessResponseProviderKeys({
                openai: { store: false },
                copilot: { store: true },
                anthropic: { thinking: { type: 'enabled' } },
            })
        ).toEqual(['openai']);
    });
});
