import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Provider } from '../database-sqlite';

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

import { buildACPConfigForProvider, prepareACPSubagentModel, resolveEffectiveACPSubagentModelId, resolveFallbackSubagentModel } from './agentExecutor';
import type { TaskRecord } from './taskManager';

const tempDirs: string[] = [];

function makeTempDir(prefix: string): string {
    const dir = mkdtempSync(path.join(os.tmpdir(), prefix));
    tempDirs.push(dir);
    return dir;
}

afterEach(() => {
    while (tempDirs.length) {
        rmSync(tempDirs.pop()!, { recursive: true, force: true });
    }
    delete process.env.ALMA_GO_BIN;
});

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
        expect(resolveEffectiveACPSubagentModelId('python3', 'Gemini 3 Pro (High)', undefined, ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(
            'Gemini 3 Pro (High)'
        );
        expect(
            resolveEffectiveACPSubagentModelId('C:\\Python312\\python.exe', 'Gemini Helium (Fast)', undefined, [
                '-u',
                'C:\\bridge\\agy_acp_run_v11.py',
            ])
        ).toBe('Gemini Helium (Fast)');
        expect(resolveEffectiveACPSubagentModelId('python3', 'Gemini 3 Pro (High)', undefined, ['-u', '/opt/bridge/other.py'])).toBe('gemini');
        expect(resolveEffectiveACPSubagentModelId('python3', 'Gemini 3 Pro (High)', undefined, ['-c', 'agy_acp_v11.py'])).toBe('gemini');
        expect(resolveEffectiveACPSubagentModelId('python3', 'Gemini 3 Pro (High)', undefined, ['-m', 'agy_acp_v11'])).toBe('gemini');
        expect(resolveEffectiveACPSubagentModelId('remote-acp', 'Gemini 3 Pro (High)')).toBe('Gemini 3 Pro (High)');
        expect(resolveEffectiveACPSubagentModelId('/opt/alma/go/alma-server', 'Gemini Helium (XHigh)', undefined, ['remote-acp-stdio'])).toBe(
            'Gemini Helium (XHigh)'
        );
        expect(
            resolveEffectiveACPSubagentModelId('', 'Gemini 3 Pro (High)', undefined, undefined, {
                acpCommand: '',
                baseURL: 'https://remote.example.com',
                apiKey: 'tok-subagent',
            })
        ).toBe('Gemini 3 Pro (High)');
    });

    it('passes provider.acpArgs when preserving explicit AGY bridge model IDs', async () => {
        const rawModel = { sessionId: 'sess-agy', sessionResponse: { configOptions: [] } };
        const languageModel = vi.fn(() => rawModel);

        await prepareACPSubagentModel(
            { languageModel },
            { acpCommand: 'python3.12', acpArgs: ['-u', '/opt/bridge/agy_acp_v11.py'] },
            'Gemini Helium (XHigh)'
        );

        expect(mocks.syncAcpSessionModel).toHaveBeenCalledWith(rawModel, 'Gemini Helium (XHigh)');
    });

    it('preserves model ID and reasoning effort for builtin remote ACP with empty acpCommand', async () => {
        const rawModel = { sessionId: 'sess-remote', sessionResponse: { configOptions: [] } };
        const languageModel = vi.fn(() => rawModel);

        await prepareACPSubagentModel(
            { languageModel },
            { acpCommand: '', baseURL: 'https://remote.example.com', apiKey: 'tok-remote' },
            'Gemini 3 Pro (High)',
            'xhigh'
        );

        expect(mocks.syncAcpSessionModel).toHaveBeenCalledWith(rawModel, 'Gemini 3 Pro (High)');
        expect(mocks.syncAcpSessionEffort).toHaveBeenCalledWith(rawModel, 'xhigh');
    });

    it('builds remote ACP subagent spawn config even when acpCommand is empty', async () => {
        const tmp = makeTempDir('alma-subagent-go-');
        const goBin = path.join(tmp, 'alma-server');
        writeFileSync(goBin, '#!/bin/sh\n', { mode: 0o755 });
        process.env.ALMA_GO_BIN = goBin;

        const provider = {
            id: 'remote-1',
            name: 'Remote AGY',
            type: 'acp',
            acpCommand: '',
            acpArgs: [],
            baseURL: 'https://remote.example.com/',
            apiKey: 'acp-provider',
            acpEnv: {
                REMOTE_ACP_TOKEN: 'tok-from-env',
                REMOTE_ACP_BRIDGE: '1',
            },
        } as unknown as Provider;

        const cfg = await buildACPConfigForProvider(provider, 'Gemini 3 Pro (High)', 'thread-parent', process.cwd());
        expect(cfg.command).toBe(goBin);
        expect(cfg.args).toEqual(['remote-acp-stdio']);
        expect(cfg.requestThreadId).toBe('thread-parent');
        expect(cfg.apiProviderEnv).toMatchObject({
            ALMA_REMOTE_ACP_URL: 'https://remote.example.com',
            ALMA_REMOTE_ACP_TOKEN: 'tok-from-env',
            REMOTE_ACP_BRIDGE: '1',
        });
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
