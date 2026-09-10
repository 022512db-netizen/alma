import { describe, expect, it } from 'vitest';
import { createDeepSeekLanguageModel, supportsDeepSeekResponsesApi } from './deepseek-language-model';

const provider = {
    id: 'deepseek',
    name: 'DeepSeek',
    type: 'deepseek',
    apiKey: 'test',
    enabled: true,
} as never;

describe('createDeepSeekLanguageModel', () => {
    it('sends a Read image as function_call_output input_image for DeepSeek Flash', async () => {
        let requestUrl = '';
        let requestBody: Record<string, unknown> = {};
        const model = createDeepSeekLanguageModel({
            provider,
            modelId: 'deepseek-flash',
            fetch: async (input, init) => {
                requestUrl = String(input);
                requestBody = JSON.parse(String(init?.body));
                throw new Error('request captured');
            },
        });

        await expect(
            model.doGenerate({
                prompt: [
                    { role: 'user', content: [{ type: 'text', text: 'Read the image.' }] },
                    {
                        role: 'assistant',
                        content: [{ type: 'tool-call', toolCallId: 'read-1', toolName: 'Read', input: { file_path: 'image.png' } }],
                    },
                    {
                        role: 'tool',
                        content: [
                            {
                                type: 'tool-result',
                                toolCallId: 'read-1',
                                toolName: 'Read',
                                output: {
                                    type: 'content',
                                    value: [
                                        { type: 'text', text: 'Image image.png' },
                                        { type: 'file', data: { type: 'data', data: 'QUJDRA==' }, mediaType: 'image/png' },
                                    ],
                                },
                            },
                        ],
                    },
                ],
            })
        ).rejects.toThrow('request captured');

        expect(requestUrl).toBe('https://api.deepseek.com/responses');
        expect(requestBody.store).toBe(false);
        expect(requestBody.input).toContainEqual({
            type: 'function_call_output',
            call_id: 'read-1',
            output: [
                { type: 'input_text', text: 'Image image.png' },
                { type: 'input_image', image_url: 'data:image/png;base64,QUJDRA==' },
            ],
        });
    });

    it.each(['deepseek-flash', 'deepseek-v4-pro', 'deepseek-v4-flash', 'deepseek-v4-flash-vision-exp'])(
        'routes supported model %s through Responses',
        async modelId => {
            let requestUrl = '';
            const model = createDeepSeekLanguageModel({
                provider,
                modelId,
                fetch: async input => {
                    requestUrl = String(input);
                    throw new Error('request captured');
                },
            });

            await expect(
                model.doGenerate({
                    prompt: [{ role: 'user', content: [{ type: 'text', text: 'Hello.' }] }],
                })
            ).rejects.toThrow('request captured');

            expect(requestUrl).toBe('https://api.deepseek.com/responses');
            expect(supportsDeepSeekResponsesApi(modelId)).toBe(true);
        }
    );

    it('forces stateless Responses replay even when a caller requests store=true', async () => {
        let requestBody: Record<string, unknown> = {};
        const model = createDeepSeekLanguageModel({
            provider,
            modelId: 'deepseek-v4-pro',
            fetch: async (_input, init) => {
                requestBody = JSON.parse(String(init?.body));
                throw new Error('request captured');
            },
        });

        await expect(
            model.doGenerate({
                prompt: [{ role: 'user', content: [{ type: 'text', text: 'Hello.' }] }],
                providerOptions: { openai: { store: true } },
            })
        ).rejects.toThrow('request captured');

        expect(requestBody.store).toBe(false);
    });

    it.each(['deepseek-chat', 'deepseek-reasoner', 'third-party-deepseek-model'])(
        'keeps legacy or unknown model %s on the native chat adapter',
        async modelId => {
            let requestUrl = '';
            const model = createDeepSeekLanguageModel({
                provider,
                modelId,
                fetch: async input => {
                    requestUrl = String(input);
                    throw new Error('request captured');
                },
            });

            await expect(
                model.doGenerate({
                    prompt: [{ role: 'user', content: [{ type: 'text', text: 'Hello.' }] }],
                })
            ).rejects.toThrow('request captured');

            expect(requestUrl).toBe('https://api.deepseek.com/chat/completions');
            expect(supportsDeepSeekResponsesApi(modelId)).toBe(false);
        }
    );
});
