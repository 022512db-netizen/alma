import { describe, expect, it } from 'vitest';
import { raftAnswerText, raftConversationTitle, raftUserText } from './raft-bridge';

describe('raft-bridge helpers', () => {
    it('a DM is the body alone; a channel names each sender', () => {
        const dm = raftUserText([{ target: 'dm:@joe', sender: { type: 'human', name: 'joe' } as any, content: 'hi', attachments: [] }]);
        expect(dm).toBe('hi');
        const ch = raftUserText([
            { target: '#general', sender: { type: 'human', name: 'joe' } as any, content: '@alma help', attachments: [] },
            { target: '#general', sender: { type: 'human', name: 'ann' } as any, content: '', attachments: [{ id: 'a', filename: 'log.txt' } as any] },
            { target: '#general', sender: { type: 'human', name: 'bob' } as any, content: '   ', attachments: [] },
        ]);
        expect(ch).toBe('@joe: @alma help\n\n@ann: [attachment: log.txt]');
    });

    it('titles the thread by target', () => {
        expect(raftConversationTitle('#general:1a2b')).toBe('Raft #general:1a2b');
    });

    it('answer text adds an AttemptCompletion result only when the text lacks it', () => {
        expect(raftAnswerText([{ type: 'text', text: 'Done.' }])).toBe('Done.');
        expect(raftAnswerText([{ type: 'text', text: 'Working' }, { type: 'tool-AttemptCompletion', output: { result: 'All set' } }])).toBe('Working\nAll set');
        expect(raftAnswerText([{ type: 'text', text: 'All  set' }, { type: 'tool-AttemptCompletion', output: { result: 'All set' } }])).toBe('All  set');
        expect(raftAnswerText([{ type: 'tool-AttemptCompletion', output: { result: 'Only result' } }])).toBe('Only result');
        expect(
            raftAnswerText([
                { type: 'text', text: 'Subagent text', parentToolCallId: 'tc_1' },
                { type: 'tool-AttemptCompletion', parentToolCallId: 'tc_1', output: { result: 'Subagent done' } },
                { type: 'text', text: 'Main answer.' },
            ])
        ).toBe('Main answer.');
    });
});
