import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    getProviderByIdFromDatabaseOnly: vi.fn(),
}));

vi.mock('./database-sqlite', () => ({
    databaseService: {
        getProviderByIdFromDatabaseOnly: mocks.getProviderByIdFromDatabaseOnly,
    },
}));

vi.mock('./plugins/providerRegistry', () => ({
    providerRegistry: {
        isPluginProvider: vi.fn(() => false),
        isAuthenticated: vi.fn(),
        getSDKType: vi.fn(),
        getSDKConfig: vi.fn(),
    },
}));

vi.mock('./copilot-service', () => ({
    copilotService: { isModelUsingResponses: vi.fn() },
    COPILOT_REQUEST_HEADERS: {},
    createCopilotFetch: vi.fn(),
}));

vi.mock('./claude-subscription-service', () => ({
    claudeSubscriptionService: {},
}));

import { getStatelessResponsesProviderOptions } from './ai-model';

describe('getStatelessResponsesProviderOptions', () => {
    beforeEach(() => {
        mocks.getProviderByIdFromDatabaseOnly.mockReset();
    });

    it('uses stateless Responses replay for future OpenAI model names such as gpt-6-astra', async () => {
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
            id: 'openai-provider',
            type: 'openai',
            enabled: true,
        });

        await expect(getStatelessResponsesProviderOptions('openai-provider:gpt-6-astra')).resolves.toEqual({
            openai: {
                store: false,
                include: ['reasoning.encrypted_content'],
                reasoningSummary: 'auto',
            },
        });
    });

    it('uses stateless Responses replay for OpenCode Go Responses-only families, even with a stale openai-chat catalog', async () => {
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
            id: 'opencode-go',
            type: 'opencode-go',
            enabled: true,
            availableModels: [
                { id: 'muse-spark-1.3-contributor', apiFormat: 'openai-chat' },
                { id: 'kimi-k3', apiFormat: 'openai-chat' },
            ],
        });

        await expect(getStatelessResponsesProviderOptions('opencode-go:muse-spark-1.3-contributor')).resolves.toEqual({
            openai: {
                store: false,
                include: ['reasoning.encrypted_content'],
                reasoningSummary: 'auto',
            },
        });
        await expect(getStatelessResponsesProviderOptions('opencode-go:kimi-k3')).resolves.toBeUndefined();
    });

    it.each(['deepseek-flash', 'deepseek-v4-pro', 'deepseek-v4-flash', 'deepseek-v4-flash-vision-exp'])(
        'uses stateless Responses replay for supported DeepSeek model %s',
        async modelId => {
            mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
                id: 'deepseek',
                type: 'deepseek',
                enabled: true,
            });

            await expect(getStatelessResponsesProviderOptions(`deepseek:${modelId}`)).resolves.toEqual({
                openai: { store: false },
            });
        }
    );

    it.each(['deepseek-chat', 'deepseek-reasoner', 'third-party-deepseek-model'])(
        'keeps legacy or unknown DeepSeek model %s off the Responses stateless policy',
        async modelId => {
            mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
                id: 'deepseek',
                type: 'deepseek',
                enabled: true,
            });

            await expect(getStatelessResponsesProviderOptions(`deepseek:${modelId}`)).resolves.toBeUndefined();
        }
    );
});
