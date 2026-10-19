import { describe, expect, it } from 'vitest';
import { findCutOffToolInput } from './cut-off-tool-input';

describe('findCutOffToolInput', () => {
    it('names the tool whose arguments were still streaming when the message ended', () => {
        expect(findCutOffToolInput([{ type: 'text' }, { type: 'tool-Bash', state: 'input-streaming' }, { type: 'step-start' }])).toBe('Bash');
        expect(findCutOffToolInput([{ type: 'dynamic-tool', toolName: 'mcp_x', state: 'input-streaming' }])).toBe('mcp_x');
    });

    it('ignores finished calls and a cut call the model already moved past', () => {
        expect(findCutOffToolInput([{ type: 'tool-Bash', state: 'output-available' }])).toBeNull();
        expect(findCutOffToolInput([{ type: 'tool-Bash', state: 'input-streaming' }, { type: 'step-start' }, { type: 'text' }])).toBeNull();
        expect(findCutOffToolInput(undefined)).toBeNull();
    });
});
