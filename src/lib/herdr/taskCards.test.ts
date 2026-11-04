import { describe, expect, it } from 'vitest';
import { herdrChatsInMessage, parseHerdrChats } from './taskCards';

describe('herdr chat cards', () => {
    it('reads the line alma herdr prints', () => {
        expect(parseHerdrChats('✅ Herdr chat started: w2:p31 [claude] in "alma"\nFolder: ~/alma')).toEqual([
            { paneId: 'w2:p31', agent: 'claude', workspace: 'alma', reused: false },
        ]);
        expect(parseHerdrChats('Herdr chat continued: hc:sp1:3 [codex] in "my blog"')[0]).toMatchObject({
            paneId: 'hc:sp1:3',
            reused: true,
            workspace: 'my blog',
        });
        expect(parseHerdrChats('nothing here')).toEqual([]);
    });

    it('finds each chat once across the turn, in Bash output of any shape', () => {
        const message = {
            parts: [
                { type: 'text', text: 'Herdr chat started: w9:p9 [claude] in "not a tool"' },
                { type: 'tool-Bash', output: { stdout: '✅ Herdr chat started: w2:p31 [claude] in "alma"' } },
                { type: 'tool-Bash', output: '✅ Herdr chat started: w2:p31 [claude] in "alma"' },
                { type: 'tool-Bash', output: [{ type: 'text', text: '✅ Herdr chat continued: w1:p2 [pi] in "Eragon_s"' }] },
            ],
        };
        expect(herdrChatsInMessage(message as never).map(c => c.paneId)).toEqual(['w2:p31', 'w1:p2']);
    });
});
