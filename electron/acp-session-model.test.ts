import { describe, expect, it, vi } from 'vitest';
import { applyAcpSessionModel, findModelConfigOption, getAcpCurrentModel, syncAcpSessionModel, type AcpLanguageModelLike } from './acp-session-model';

/** session/new response of current Claude Code adapters: configOptions only, no `models`. */
function claudeConfigOptions(currentValue = 'default') {
    return [
        { id: 'mode', name: 'Mode', category: 'mode', type: 'select', currentValue: 'default', options: [{ value: 'default' }, { value: 'plan' }] },
        {
            id: 'model',
            name: 'Model',
            category: 'model',
            type: 'select',
            currentValue,
            options: [{ value: 'default' }, { value: 'opus[1m]' }, { value: 'sonnet' }, { value: 'haiku' }],
        },
    ];
}

/** Mimics acp-ai-provider's ACPLanguageModel against an agent without session/set_model. */
function fakeClaudeModel() {
    let sessionCounter = 0;
    const setSessionConfigOption = vi.fn(async ({ value }: { sessionId: string; configId: string; value: string }) => ({
        configOptions: claudeConfigOptions(value),
    }));
    const unstable_setSessionModel = vi.fn(async () => {
        throw new Error('Method not found: session/set_model');
    });
    const model: AcpLanguageModelLike & { newSession: () => void } = {
        sessionId: null,
        sessionResponse: null,
        currentModelId: null,
        connection: { setSessionConfigOption },
        async setModel() {
            await unstable_setSessionModel();
        },
        newSession() {
            sessionCounter++;
            this.sessionId = `s${sessionCounter}`;
            this.sessionResponse = { sessionId: this.sessionId, configOptions: claudeConfigOptions() };
        },
        async startSession(...args: unknown[]) {
            // Like the provider: open a session when none exists, or a fresh one when tools arrive.
            if (!this.sessionId || args[0] === 'tools-added') this.newSession();
        },
    };
    return { model, setSessionConfigOption, unstable_setSessionModel };
}

describe('acp-session-model', () => {
    it('finds the model selector by category', () => {
        expect(findModelConfigOption({ configOptions: claudeConfigOptions() })?.id).toBe('model');
        expect(findModelConfigOption({ models: { availableModels: [{ modelId: 'gpt-5' }] } })).toBeUndefined();
    });

    it('switches a Claude Code session through session/set_config_option, not session/set_model', async () => {
        const { model, setSessionConfigOption, unstable_setSessionModel } = fakeClaudeModel();
        await model.startSession!();

        expect(await applyAcpSessionModel(model, 'opus[1m]')).toBe('config_option');
        expect(setSessionConfigOption).toHaveBeenCalledWith({ sessionId: 's1', configId: 'model', value: 'opus[1m]' });
        expect(unstable_setSessionModel).not.toHaveBeenCalled();
        expect(getAcpCurrentModel(model)).toBe('opus[1m]');

        // Switching mid-thread on the same, reused session.
        await applyAcpSessionModel(model, 'haiku');
        expect(setSessionConfigOption).toHaveBeenLastCalledWith({ sessionId: 's1', configId: 'model', value: 'haiku' });
        expect(getAcpCurrentModel(model)).toBe('haiku');
    });

    it('sends "default" when the agent lists it, so switching back to the default works', async () => {
        const { model, setSessionConfigOption } = fakeClaudeModel();
        await model.startSession!();
        await applyAcpSessionModel(model, 'sonnet');
        expect(await applyAcpSessionModel(model, 'default')).toBe('config_option');
        expect(setSessionConfigOption).toHaveBeenLastCalledWith({ sessionId: 's1', configId: 'model', value: 'default' });
    });

    it('falls back to session/set_model for agents that advertise the legacy models block', async () => {
        const setModel = vi.fn(async () => {});
        const model: AcpLanguageModelLike = {
            sessionId: 'c1',
            sessionResponse: { sessionId: 'c1', models: { currentModelId: 'gpt-5', availableModels: [{ modelId: 'gpt-5' }, { modelId: 'gpt-5-codex' }] } },
            setModel,
        };
        expect(await applyAcpSessionModel(model, 'gpt-5-codex')).toBe('set_model');
        expect(setModel).toHaveBeenCalledWith('gpt-5-codex');
        // No agent "default" option: leave the agent's own choice alone.
        expect(await applyAcpSessionModel(model, 'default')).toBe('skipped');
        expect(setModel).toHaveBeenCalledTimes(1);
    });

    it('re-applies the pinned model to a session the provider opens later', async () => {
        const { model, setSessionConfigOption } = fakeClaudeModel();
        await model.startSession!();
        await syncAcpSessionModel(model, 'opus[1m]');
        expect(setSessionConfigOption).toHaveBeenCalledTimes(1);

        // Same session on the next prompt: nothing re-sent by the hook.
        await model.startSession!();
        expect(setSessionConfigOption).toHaveBeenCalledTimes(1);

        // The provider opens a fresh session (e.g. client MCP tools attached on first prompt).
        await model.startSession!('tools-added');
        expect(model.sessionId).toBe('s2');
        expect(setSessionConfigOption).toHaveBeenLastCalledWith({ sessionId: 's2', configId: 'model', value: 'opus[1m]' });
        expect(getAcpCurrentModel(model)).toBe('opus[1m]');

        // A later switch updates the pin for future sessions too.
        await syncAcpSessionModel(model, 'sonnet');
        await model.startSession!('tools-added');
        expect(setSessionConfigOption).toHaveBeenLastCalledWith({ sessionId: 's3', configId: 'model', value: 'sonnet' });
    });

    it('applies the pin once the session exists when it was requested before connecting', async () => {
        const { model, setSessionConfigOption } = fakeClaudeModel();
        await expect(syncAcpSessionModel(model, 'haiku')).rejects.toThrow();
        await model.startSession!();
        expect(setSessionConfigOption).toHaveBeenCalledWith({ sessionId: 's1', configId: 'model', value: 'haiku' });
    });
});
