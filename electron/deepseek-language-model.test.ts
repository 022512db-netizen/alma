import { describe, expect, it } from 'vitest';
import { createDeepSeekLanguageModel } from './deepseek-language-model';

const provider = {
    id: 'deepseek',
    name: 'DeepSeek',
    type: 'deepseek',
    apiKey: 'test',
    enabled: true,
} as never;

describe('createDeepSeekLanguageModel', () => {
    it('sends a Read image as function_call_output input_image for a vision-enabled model', async () => {
        let requestUrl = '';
        let requestBody: Record<string, unknown> = {};
        const model = createDeepSeekLanguageModel({
            provider,
            modelId: 'deepseek-flash',
            vision: true,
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
                providerOptions: { openai: { store: false } },
            })
        ).rejects.toThrow('request captured');

        expect(requestUrl).toBe('https://api.deepseek.com/responses');
        expect(requestBody.input).toContainEqual({
            type: 'function_call_output',
            call_id: 'read-1',
            output: [
                { type: 'input_text', text: 'Image image.png' },
                { type: 'input_image', image_url: 'data:image/png;base64,QUJDRA==' },
            ],
        });
    });

    it('keeps text-only DeepSeek models on the native chat adapter', async () => {
        let requestUrl = '';
        const model = createDeepSeekLanguageModel({
            provider,
            modelId: 'deepseek-reasoner',
            vision: false,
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
    });
});
