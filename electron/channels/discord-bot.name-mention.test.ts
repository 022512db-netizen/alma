import { describe, expect, it } from 'vitest';
import { nameMentionTriggersReply } from './discord-bot';

describe('nameMentionTriggersReply', () => {
    it('treats a bare "alma" as addressing the bot by default', () => {
        expect(nameMentionTriggersReply('hey Alma, what do you think?', { mentionOnly: false, fromBot: false })).toBe(true);
    });

    it('ignores the name in mention-only mode', () => {
        expect(nameMentionTriggersReply('hey Alma, what do you think?', { mentionOnly: true, fromBot: false })).toBe(false);
    });

    it('never lets another bot trigger a reply by name', () => {
        expect(nameMentionTriggersReply('Alma said something earlier', { mentionOnly: false, fromBot: true })).toBe(false);
    });

    it('does not fire without the name', () => {
        expect(nameMentionTriggersReply('just chatting', { mentionOnly: false, fromBot: false })).toBe(false);
    });
});
