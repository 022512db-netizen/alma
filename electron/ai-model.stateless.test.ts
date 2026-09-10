import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    getProviderByIdFromDatabaseOnly: vi.fn(),
    resolveModelCapabilities: vi.fn(),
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

vi.mock('./resolve-model-capabilities', () => ({
    resolveModelCapabilities: mocks.resolveModelCapabilities,
}));

import { getStatelessResponsesProviderOptions } from './ai-model';

describe('getStatelessResponsesProviderOptions', () => {
    beforeEach(() => {
        mocks.getProviderByIdFromDatabaseOnly.mockReset();
        mocks.resolveModelCapabilities.mockReset();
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

    it('uses stateless Responses replay for vision-enabled DeepSeek models', async () => {
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
            id: 'deepseek',
            type: 'deepseek',
            enabled: true,
        });
        mocks.resolveModelCapabilities.mockResolvedValue({ vision: true });

        await expect(getStatelessResponsesProviderOptions('deepseek:deepseek-flash')).resolves.toEqual({
            openai: { store: false },
        });
    });

    it('keeps text-only DeepSeek models off the Responses stateless policy', async () => {
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({
            id: 'deepseek',
            type: 'deepseek',
            enabled: true,
        });
        mocks.resolveModelCapabilities.mockResolvedValue({ vision: false });

        await expect(getStatelessResponsesProviderOptions('deepseek:deepseek-reasoner')).resolves.toBeUndefined();
    });
});
