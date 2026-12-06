import { describe, expect, it } from 'vitest';
import { explicitACPModel } from './explicit-acp-model';

const providers: Record<string, { type: string; enabled: boolean }> = {
    'antigravity-acp': { type: 'acp', enabled: true },
    'codex-acp': { type: 'acp', enabled: false },
    openai: { type: 'openai', enabled: true },
};
const lookup = (id: string) => providers[id];

describe('explicitACPModel', () => {
    it('takes a model on an enabled ACP provider', () => {
        expect(explicitACPModel('antigravity-acp:gemini-3-pro', lookup)).toEqual({ provider: providers['antigravity-acp'], modelId: 'gemini-3-pro' });
    });

    it('leaves API models, disabled ACP providers, unknown providers and no model to the built-in agent', () => {
        expect(explicitACPModel('openai:gpt-6', lookup)).toBeNull();
        expect(explicitACPModel('codex-acp:gpt-6.2-sol', lookup)).toBeNull();
        expect(explicitACPModel('gone:model', lookup)).toBeNull();
        expect(explicitACPModel('', lookup)).toBeNull();
        expect(explicitACPModel(undefined, lookup)).toBeNull();
    });
});
