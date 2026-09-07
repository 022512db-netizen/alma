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
});
