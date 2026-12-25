import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    syncAcpSessionModel: vi.fn(async () => 'config_option'),
    syncAcpSessionEffort: vi.fn(async () => 'config_option'),
    getProviderByIdFromDatabaseOnly: vi.fn(),
    getThreadById: vi.fn(),
    getAIModelByProviderId: vi.fn(async () => null),
}));

vi.mock('../acp-session-model', async importOriginal => {
    const actual = await importOriginal<typeof import('../acp-session-model')>();
    return {
        ...actual,
        syncAcpSessionModel: mocks.syncAcpSessionModel,
        syncAcpSessionEffort: mocks.syncAcpSessionEffort,
    };
});

vi.mock('../database-sqlite', () => ({
    databaseService: {
        getProviderByIdFromDatabaseOnly: mocks.getProviderByIdFromDatabaseOnly,
        getThreadById: mocks.getThreadById,
    },
}));

vi.mock('../ai-model', () => ({
    getAIModelByProviderId: mocks.getAIModelByProviderId,
    getStatelessResponsesProviderOptions: vi.fn(),
}));

import { prepareACPSubagentModel, resolveEffectiveACPSubagentModelId, resolveFallbackSubagentModel } from './agentExecutor';
import type { TaskRecord } from './taskManager';

function makeTask(overrides: Partial<TaskRecord> = {}): TaskRecord {
    return {
        id: 'task-1',
        description: 'test',
        prompt: 'do something',
        subagentType: 'general-purpose',
        status: 'created',
        messages: [],
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
        ...overrides,
    } as TaskRecord;
}

describe('ACP subagent model and reasoning effort sync', () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    it('calls languageModel() without args and syncs model before reasoning effort', async () => {
        const order: string[] = [];
        mocks.syncAcpSessionModel.mockImplementationOnce(async () => {
            order.push('model');
            return 'config_option';
        });
        mocks.syncAcpSessionEffort.mockImplementationOnce(async () => {
            order.push('effort');
            return 'config_option';
        });

        const rawModel = {
            sessionId: 'sess-1',
            sessionResponse: {
                configOptions: [
                    {
                        id: 'model',
                        category: 'model',
                        type: 'select',
                        currentValue: 'default-model',
                        options: [{ value: 'default-model' }, { value: 'gemini-helium' }],
                    },
                ],
            },
        };
        const languageModel = vi.fn(() => rawModel);

        const returned = await prepareACPSubagentModel({ languageModel }, { acpCommand: 'custom-acp' }, 'gemini-helium', 'high');

        expect(returned).toBe(rawModel);
        expect(languageModel).toHaveBeenCalledTimes(1);
        expect(languageModel).toHaveBeenCalledWith();
        expect(mocks.syncAcpSessionModel).toHaveBeenCalledWith(rawModel, 'gemini-helium');
        expect(mocks.syncAcpSessionEffort).toHaveBeenCalledWith(rawModel, 'high');
        expect(order).toEqual(['model', 'effort']);
    });

    it('preserves exact model IDs for agy, dsh, tuples, and advertised choices', () => {
        expect(resolveEffectiveACPSubagentModelId('agy', 'Gemini 3 Pro (High)')).toBe('Gemini 3 Pro (High)');
        expect(resolveEffectiveACPSubagentModelId('dsh', '["provider","Model"]')).toBe('["provider","Model"]');
        expect(
            resolveEffectiveACPSubagentModelId('python3', 'Gemini Helium (Fast)', {
                configOptions: [
                    {
                        id: 'model',
                        category: 'model',
                        type: 'select',
                        options: [{ options: [{ value: 'Gemini Helium (Fast)' }] }],
                    },
                ],
            })
        ).toBe('Gemini Helium (Fast)');
        expect(resolveEffectiveACPSubagentModelId('claude-code-acp', 'Opus (recommended)')).toBe('opus');
    });

    it('falls back to thread model and permits explicit ACP models without an active turn context', async () => {
        mocks.getThreadById.mockReturnValue({ model: 'my-acp:Gemini 3 Pro (High)' });
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue({ id: 'my-acp', type: 'acp', enabled: true });

        const task = makeTask({ parentThreadId: 'thread-1' });
        const model = await resolveFallbackSubagentModel(task, { threadId: 'thread-1' });

        expect(task.model).toBe('my-acp:Gemini 3 Pro (High)');
        expect(model).toEqual({});
    });

    it('returns null when neither an active model, explicit ACP model, nor builtin model resolves', async () => {
        mocks.getThreadById.mockReturnValue(null);
        mocks.getProviderByIdFromDatabaseOnly.mockReturnValue(null);

        const task = makeTask();
        const model = await resolveFallbackSubagentModel(task, { threadId: 'thread-missing' });

        expect(model).toBeNull();
    });
});
