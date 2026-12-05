import { createAnthropic } from '@ai-sdk/anthropic';
import { createAzure } from '@ai-sdk/azure';
import { createDeepSeek } from '@ai-sdk/deepseek';
import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { createOpenAI } from '@ai-sdk/openai';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import type { LanguageModelV3Prompt, LanguageModelV4, LanguageModelV4Prompt } from '@ai-sdk/provider';
import { createOpenRouter } from '@openrouter/ai-sdk-provider';
import { describe, expect, it } from 'vitest';

import { DATABASE_PROVIDER_TYPES, PROVIDER_TYPES, providers, type ProviderType } from './database-schema';
import { createAihubmixChatLanguageModel, createAihubmixResponsesLanguageModel } from './aihubmix-language-model';
import { withUniversalMultimodalInput } from './multimodal-input';
import { createOpenaiCompatible as createCopilotCompatible } from './copilot-sdk';
import { createDeepSeekLanguageModel } from './deepseek-language-model';
import { DATABASE_PROVIDER_TYPES as RENDERER_DATABASE_PROVIDER_TYPES, PROVIDER_TYPES as RENDERER_PROVIDER_TYPES } from '../shared/lib/provider-constants';

const SERIALIZING_TRANSPORT_CASES = [
    {
        name: 'OpenAI Chat',
        transport: 'openai-chat',
        imageMarker: 'image_url',
        create: (captureFetch: typeof fetch) => createOpenAI({ apiKey: 'test', fetch: captureFetch }).chat('gpt-4o'),
    },
    {
        name: 'OpenAI Responses',
        transport: 'openai-responses',
        imageMarker: 'input_image',
        create: (captureFetch: typeof fetch) => createOpenAI({ apiKey: 'test', fetch: captureFetch }).responses('gpt-5'),
    },
    {
        name: 'OpenAI-compatible',
        transport: 'openai-compatible-chat',
        imageMarker: 'image_url',
        create: (captureFetch: typeof fetch) =>
            createOpenAICompatible({ name: 'compatible', apiKey: 'test', baseURL: 'https://example.invalid/v1', fetch: captureFetch }).chatModel('vision'),
    },
    {
        name: 'Anthropic',
        transport: 'anthropic',
        imageMarker: 'source',
        create: (captureFetch: typeof fetch) => createAnthropic({ apiKey: 'test', fetch: captureFetch })('claude-sonnet-4-6'),
    },
    {
        name: 'Google Generative AI',
        transport: 'google',
        imageMarker: 'inlineData',
        create: (captureFetch: typeof fetch) => createGoogleGenerativeAI({ apiKey: 'test', fetch: captureFetch })('gemini-2.5-flash'),
    },
    {
        name: 'OpenRouter',
        transport: 'openrouter',
        imageMarker: 'image_url',
        create: (captureFetch: typeof fetch) => createOpenRouter({ apiKey: 'test', fetch: captureFetch })('openai/gpt-4o'),
    },
    {
        name: 'Azure OpenAI',
        transport: 'azure-chat',
        imageMarker: 'image_url',
        create: (captureFetch: typeof fetch) =>
            createAzure({ resourceName: 'test-resource', apiKey: 'test', fetch: captureFetch, useDeploymentBasedUrls: true }).chat('gpt-4o'),
    },
    {
        name: 'Azure OpenAI Responses',
        transport: 'azure-responses',
        imageMarker: 'input_image',
        create: (captureFetch: typeof fetch) =>
            createAzure({ resourceName: 'test-resource', apiKey: 'test', fetch: captureFetch, useDeploymentBasedUrls: false }).responses('gpt-5'),
    },
    {
        name: 'DeepSeek Responses',
        transport: 'deepseek-responses',
        imageMarker: 'input_image',
        create: (captureFetch: typeof fetch) =>
            createDeepSeekLanguageModel({
                provider: { id: 'deepseek', name: 'DeepSeek', type: 'deepseek', apiKey: 'test', enabled: true } as never,
                modelId: 'deepseek-flash',
                fetch: captureFetch,
            }),
    },
    {
        name: 'AIHubMix Chat',
        transport: 'aihubmix-chat',
        imageMarker: 'image_url',
        create: (captureFetch: typeof fetch) =>
            createAihubmixChatLanguageModel({ apiKey: 'test', baseURL: 'https://example.invalid/v1', modelId: 'vision-model', fetch: captureFetch }),
    },
    {
        name: 'AIHubMix Responses',
        transport: 'aihubmix-responses',
        imageMarker: 'input_image',
        create: (captureFetch: typeof fetch) =>
            createAihubmixResponsesLanguageModel({
                apiKey: 'test',
                baseURL: 'https://example.invalid/v1',
                modelId: 'vision-model',
                fetch: captureFetch,
            }),
    },
] as const;

const COPILOT_TRANSPORT_CASES = [
    { name: 'Chat', transport: 'copilot-chat-v3', create: (copilot: ReturnType<typeof createCopilotCompatible>) => copilot.chat('gpt-4o') },
    {
        name: 'Responses',
        transport: 'copilot-responses-v3',
        create: (copilot: ReturnType<typeof createCopilotCompatible>) => copilot.responses('gpt-5'),
    },
] as const;

const DEEPSEEK_CHAT_TRANSPORT = 'deepseek-chat' as const;
const GENERIC_MODEL_TRANSPORT = 'generic-v3-v4' as const;
const EXERCISED_TRANSPORTS = [
    ...SERIALIZING_TRANSPORT_CASES.map(testCase => testCase.transport),
    ...COPILOT_TRANSPORT_CASES.map(testCase => testCase.transport),
    DEEPSEEK_CHAT_TRANSPORT,
    GENERIC_MODEL_TRANSPORT,
] as const;

type ExercisedTransport = (typeof EXERCISED_TRANSPORTS)[number];

/**
 * Exhaustive provider-to-wire inventory. `satisfies` catches missing providers
 * during typecheck, while the runtime key assertion below catches the same
 * omission in Vitest even when a contributor only runs tests.
 */
const PROVIDER_TRANSPORTS = {
    openai: ['openai-chat', 'openai-responses'],
    anthropic: ['anthropic'],
    google: ['google'],
    aihubmix: ['aihubmix-chat', 'aihubmix-responses'],
    openrouter: ['openrouter'],
    deepseek: ['deepseek-chat', 'deepseek-responses'],
    copilot: ['copilot-chat-v3', 'copilot-responses-v3'],
    azure: ['azure-chat', 'azure-responses'],
    moonshot: ['openai-compatible-chat'],
    custom: ['openai-compatible-chat', 'openai-responses', 'anthropic'],
    acp: ['generic-v3-v4'],
    'claude-subscription': ['anthropic'],
    'zai-coding-plan': ['openai-compatible-chat'],
    'kimi-coding-plan': ['anthropic'],
    'opencode-go': ['openai-compatible-chat', 'anthropic'],
    'cloudflare-ai-gateway': ['openai-chat', 'anthropic', 'google'],
    ollama: ['openai-compatible-chat'],
    volcengine: ['openai-compatible-chat'],
    plugin: ['openai-chat', 'openai-responses', 'openai-compatible-chat', 'anthropic', 'google'],
} as const satisfies Record<ProviderType, readonly ExercisedTransport[]>;

const IMAGE_BASE64 = 'QUJDRA==';
const PROMPT: LanguageModelV4Prompt = [
    { role: 'user', content: [{ type: 'text', text: 'Inspect the screenshot.' }] },
    {
        role: 'assistant',
        content: [{ type: 'tool-call', toolCallId: 'read-1', toolName: 'Read', input: { file_path: 'screen.png' } }],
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
                        { type: 'text', text: 'Screenshot loaded.' },
                        { type: 'file', mediaType: 'image/png', data: { type: 'data', data: IMAGE_BASE64 } },
                    ],
                },
            },
        ],
    },
];

async function captureRequestBody(createModel: (captureFetch: typeof fetch) => LanguageModelV4): Promise<Record<string, unknown>> {
    let body: Record<string, unknown> | undefined;
    const captureFetch: typeof fetch = async (_input, init) => {
        body = JSON.parse(String(init?.body));
        throw new Error('request captured');
    };
    const model = withUniversalMultimodalInput(createModel(captureFetch));
    await expect(model.doGenerate({ prompt: PROMPT })).rejects.toThrow('request captured');
    expect(body).toBeDefined();
    return body!;
}

describe('multimodal provider request matrix', () => {
    it.each(SERIALIZING_TRANSPORT_CASES)('serializes tool-returned images correctly through $name', async ({ create, imageMarker }) => {
        const body = await captureRequestBody(create);
        const serialized = JSON.stringify(body);

        expect(serialized).toContain(IMAGE_BASE64);
        expect(serialized).toContain(imageMarker);
        expect(serialized.match(new RegExp(IMAGE_BASE64, 'g'))).toHaveLength(1);
        // The tool output keeps its text but not a JSON-stringified copy of the image.
        expect(serialized).toContain('Screenshot loaded.');
        expect(serialized).not.toContain(`\\"data\\":\\"${IMAGE_BASE64}\\"`);
    });

    it('keeps DeepSeek Chat text intact without leaking unsupported image bytes as JSON', async () => {
        const body = await captureRequestBody(captureFetch => createDeepSeek({ apiKey: 'test', fetch: captureFetch })('deepseek-chat'));
        const serialized = JSON.stringify(body);

        // The native DeepSeek Chat API is text-only. Vision-capable DeepSeek
        // models are routed through Responses; legacy Chat must degrade safely.
        expect(serialized).toContain('Screenshot loaded.');
        expect(serialized).toContain('Images returned by the preceding tool call:');
        expect(serialized).not.toContain(IMAGE_BASE64);
        expect(serialized).not.toContain('image_url');
    });

    it.each(COPILOT_TRANSPORT_CASES)('serializes images through Alma custom Copilot V3 $name adapter', async ({ create }) => {
        let body: Record<string, unknown> | undefined;
        const copilot = createCopilotCompatible({
            name: 'github-copilot',
            apiKey: 'test',
            baseURL: 'https://example.invalid',
            fetch: async (_input, init) => {
                body = JSON.parse(String(init?.body));
                throw new Error('request captured');
            },
        });
        const model = withUniversalMultimodalInput(create(copilot));
        const prompt: LanguageModelV3Prompt = [
            { role: 'assistant', content: [{ type: 'tool-call', toolCallId: 'read-1', toolName: 'Read', input: {} }] },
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
                                { type: 'text', text: 'Screenshot loaded.' },
                                { type: 'file-data', mediaType: 'image/png', data: IMAGE_BASE64 },
                            ],
                        },
                    },
                ],
            },
        ];

        await expect(model.doGenerate({ prompt })).rejects.toThrow('request captured');
        const serialized = JSON.stringify(body);
        expect(serialized).toContain('image_url');
        expect(serialized).toContain(IMAGE_BASE64);
        expect(serialized.match(new RegExp(IMAGE_BASE64, 'g'))).toHaveLength(1);
    });

    it('keeps database schema, renderer, and stored column provider inventories identical', () => {
        expect([...DATABASE_PROVIDER_TYPES].sort()).toEqual([...RENDERER_DATABASE_PROVIDER_TYPES].sort());
        expect([...PROVIDER_TYPES].sort()).toEqual([...RENDERER_PROVIDER_TYPES].sort());
        expect([...(providers.type.enumValues ?? [])].sort()).toEqual([...DATABASE_PROVIDER_TYPES].sort());
    });

    it('requires every supported provider to use only an exercised multimodal transport', () => {
        expect(Object.keys(PROVIDER_TRANSPORTS).sort()).toEqual([...PROVIDER_TYPES].sort());
        const exercised = new Set<string>(EXERCISED_TRANSPORTS);
        for (const providerType of PROVIDER_TYPES) {
            expect(PROVIDER_TRANSPORTS[providerType].length, `${providerType} must declare at least one transport`).toBeGreaterThan(0);
            for (const transport of PROVIDER_TRANSPORTS[providerType]) {
                expect(exercised.has(transport), `${providerType} uses untested transport ${transport}`).toBe(true);
            }
        }
    });
});
