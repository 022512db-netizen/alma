import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// 2026-12-06: the agent named herdr chats by pane id only (`w2:p7`), which tells
// the user nothing and can't be tapped. The rule that every chat a reply mentions
// gets its card ships in the bundled skills, for every user, not only in one
// person's ~/.config/alma/SYSTEM.md.
const read = (skill: string) => readFileSync(new URL(`../${skill}/SKILL.md`, import.meta.url), 'utf8');

describe('herdr card rule in the bundled skills', () => {
    it('herdr: every chat a reply mentions gets its card, busy or not', () => {
        const s = read('herdr');
        expect(s).toContain('## Rule: every herdr chat you mention gets its card');
        expect(s).toContain('run `alma herdr card --pane <pane>`');
        expect(s).toContain('One card per chat. Mention three chats, give three cards');
        expect(s).toContain('A busy chat is never a reason to skip its card.');
        expect(s).toContain('an id without its card tells them nothing');
        // Before step 1, so it is read before any of the steps that mention a chat.
        expect(s.indexOf('## Rule: every herdr chat')).toBeLessThan(s.indexOf('## 1. Find the workspace'));
    });

    it('personal-agent: the main conversation carries the card of each chat it tells the user about', () => {
        const s = read('personal-agent');
        expect(s).toContain('that reply carries the chat\'s card, one card per chat you mention');
        expect(s).toContain('run `alma herdr card --pane <pane>` in the same turn');
        expect(s).toContain('do it even while the chat is busy');
    });
});
