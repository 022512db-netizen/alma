import type { ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';
import { steeredPrompt } from './steerFold';

const prior: ModelMessage[] = [{ role: 'user', content: 'fix the build' }];
const response: ModelMessage[] = [{ role: 'assistant', content: [{ type: 'tool-call', toolCallId: 'call_1', toolName: 'Bash', input: { command: 'ls' } }] }];
const steer: ModelMessage[] = [{ role: 'user', content: 'also run the tests' }];

describe('steering a turn (Discord: ferock)', () => {
    it('keeps the model output so far before the user message', () => {
        expect(steeredPrompt(prior, response, steer, false)).toEqual([...prior, ...response, ...steer]);
    });

    it('sends an ACP agent only the user message: its session has the output and its tool calls have no results', () => {
        expect(steeredPrompt(prior, response, steer, true)).toEqual([...prior, ...steer]);
    });
});
