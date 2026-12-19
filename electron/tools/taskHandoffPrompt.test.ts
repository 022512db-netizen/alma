import { describe, expect, it } from 'vitest';
import { taskHandoffText, taskPromptWithHandoff } from './taskHandoffPrompt';

describe('taskPromptWithHandoff', () => {
    it('tells every field of the handoff after the prompt (Discord: jujuxia, #786)', () => {
        expect(
            taskPromptWithHandoff('Check the ledger.', {
                goal: ' G1 ',
                context: ['C1', ' ', 'C2'],
                constraints: '["K1"]',
                deliverable: 'D1',
                acceptanceCriteria: ['A1'],
                artifactRefs: ['/tmp/x.md'],
                writeBack: 'summary',
            })
        ).toBe(
            'Check the ledger.\n\n<handoff>\nGoal: G1\nContext:\n- C1\n- C2\nConstraints:\n- K1\nDeliverable: D1\nAcceptance criteria:\n- A1\nArtifacts to inspect:\n- /tmp/x.md\nWrite back as: summary\n</handoff>'
        );
    });

    it('leaves the prompt as it is when the handoff says nothing', () => {
        expect(taskPromptWithHandoff('p', undefined)).toBe('p');
        expect(taskPromptWithHandoff('p', { context: [], goal: ' ' })).toBe('p');
        expect(taskPromptWithHandoff('p', { harness: { enabled: false } } as never)).toBe('p');
    });

    it('a lone string list field is one item', () => {
        expect(taskHandoffText({ constraints: 'read only' })).toBe('<handoff>\nConstraints:\n- read only\n</handoff>');
    });
});
