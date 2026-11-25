import { describe, expect, it } from 'vitest';
import { REASONING_LOOP_MESSAGE, createReasoningLoopGuard, reasoningLooping } from './reasoningLoop';

const passage =
    'Okay, so the user wants the summary table. I should list each file with its size and then sort by date. Let me write the table now and double-check the columns.\n\n';

function varied(n: number): string {
    let s = '';
    for (let i = 0; s.length < n; i++) {
        s += `Step ${i}: check the ${(i * 7) % 13}-th branch of the parser; the case at line ${40 + i * 3} reads token ${(i * i) % 97}.\n`;
    }
    return s;
}

// Same cases as server-go/internal/turns/reasoningloop_test.go.
describe('reasoningLooping', () => {
    it.each([
        ['paragraph loop', varied(3000) + passage.repeat(30), true],
        ['short phrase loop', varied(500) + 'I will now proceed. '.repeat(300), true],
        ['single character run', 'Thinking' + '='.repeat(5000), true],
        ['varied thinking', varied(40000), false],
        ['too short a run', varied(3000) + passage.repeat(3), false],
        ['few copies of a long passage', varied(3000) + varied(1500).repeat(3), false],
        ['loop that ended', passage.repeat(30) + varied(6000), false],
        ['short text', 'ab'.repeat(100), false],
    ])('%s', (_name, text, want) => {
        expect(reasoningLooping(text)).toBe(want);
    });
});

describe('createReasoningLoopGuard', () => {
    it('stops only a reasoning part that is still streaming', () => {
        const loop = 'Let me reconsider the approach once more. '.repeat(200);
        const guard = createReasoningLoopGuard();
        expect(
            guard.check([
                { type: 'reasoning', state: 'done', text: loop },
                { type: 'text', state: 'streaming', text: loop },
            ])
        ).toBeNull();
        const err = guard.check([{ type: 'reasoning', state: 'streaming', text: loop }]);
        expect(err?.name).toBe('ReasoningLoopError');
        expect(err?.message).toBe(REASONING_LOOP_MESSAGE);
        expect(REASONING_LOOP_MESSAGE).not.toMatch(/\d|network|rate limit|overloaded|terminated/i);
    });
});
