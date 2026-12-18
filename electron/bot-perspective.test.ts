import { describe, expect, it } from 'vitest';
import { BOT_TURN_CUE_ID, botTurnCue, endsOnUser, isBotPerspectiveTurn, projectBotPerspective } from './bot-perspective';

const firstText = (m: { parts?: unknown[] }) => (m.parts?.[0] as { text?: string } | undefined)?.text;
const by = (botId: string, name: string, slug: string) => ({ botAuthor: { botId, name, slug } });

describe('bot perspective (Discord: wembyfmvp)', () => {
    const room = [
        { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Plan the launch' }] },
        {
            id: 'a1',
            role: 'assistant',
            metadata: by('b-writer', 'Writer', 'writer'),
            parts: [
                { type: 'reasoning', text: 'thinking…' },
                { type: 'text', text: 'Draft is ready.' },
                { type: 'tool-Bash', state: 'output-available' },
            ],
        },
        { id: 'a2', role: 'assistant', metadata: by('b-critic', 'Critic', 'critic'), parts: [{ type: 'text', text: 'Too long.' }] },
    ];

    it("turns a peer's reply into an attributed user message and keeps the bot's own reply whole", () => {
        const out = projectBotPerspective(room, 'b-critic');
        expect(out.map(m => m.role)).toEqual(['user', 'user', 'assistant']);
        expect(out[0].parts?.[0].text).toBe('[Owner (User)]: Plan the launch');
        expect(out[1]).toEqual({ id: 'a1', role: 'user', parts: [{ type: 'text', text: '[Writer (@writer)]: Draft is ready.' }] });
        expect(out[2]).toBe(room[2]);
        // The stored rows are left as they were.
        expect(room[0].parts[0].text).toBe('Plan the launch');
    });

    it("a member's turn after another bot ends on a user message", () => {
        expect(endsOnUser(projectBotPerspective(room, 'b-writer'))).toBe(true);
    });

    it('a bot that spoke last gets the room context as its own trailing user message', () => {
        const out = projectBotPerspective(room, 'b-critic');
        expect(endsOnUser(out)).toBe(false);
        expect(botTurnCue('<bot_room>…</bot_room>')).toEqual({
            id: BOT_TURN_CUE_ID,
            role: 'user',
            parts: [{ type: 'text', text: '<bot_room>…</bot_room>' }],
        });
    });

    it('drops hidden duplicates and replies with no text, and treats an unsigned reply as Alma', () => {
        const out = projectBotPerspective(
            [
                { id: 'u', role: 'user', parts: [{ type: 'text', text: '[Owner (User)]: hi' }] },
                { id: 'd', role: 'assistant', metadata: { personalDuplicateOf: 'x' }, parts: [{ type: 'text', text: 'dup' }] },
                { id: 't', role: 'assistant', metadata: by('b-writer', 'Writer', 'writer'), parts: [{ type: 'tool-Bash' }] },
                { id: 'n', role: 'assistant', parts: [{ type: 'text', text: 'hello' }] },
            ],
            'b-critic'
        );
        expect(out.map(m => m.id)).toEqual(['u', 'n']);
        expect(firstText(out[0])).toBe('[Owner (User)]: hi');
        expect(firstText(out[1])).toBe('[Alma (@alma)]: hello');
    });

    it('applies only to bot turns', () => {
        expect(isBotPerspectiveTurn('bot-room', undefined)).toBe(true);
        expect(isBotPerspectiveTurn('team-bot', undefined)).toBe(true);
        expect(isBotPerspectiveTurn(undefined, 'room-1')).toBe(true);
        expect(isBotPerspectiveTurn(undefined, undefined)).toBe(false);
        expect(isBotPerspectiveTurn('telegram', undefined)).toBe(false);
    });
});
