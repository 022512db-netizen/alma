import { describe, expect, it } from 'vitest';
import type { ModelMessage } from 'ai';
import { applyTurnContext, placeTurnContexts, type TurnContext } from './turnContext';

const user = (text: string): ModelMessage => ({ role: 'user', content: [{ type: 'text', text }] });
const assistant = (text: string): ModelMessage => ({ role: 'assistant', content: [{ type: 'text', text }] });

describe('applyTurnContext', () => {
    it('puts the context block in front of the memory part, as the first request did', () => {
        const message = user('hi') as Extract<ModelMessage, { role: 'user' }>;
        applyTurnContext(message, { memory: 'MEM', dynamic: 'DYN' });
        expect(message.content).toEqual([
            { type: 'text', text: '[Context: DYN]\n\nMEM' },
            { type: 'text', text: 'hi' },
        ]);
    });
});

describe('placeTurnContexts', () => {
    const fresh = { memory: 'MEM2', dynamic: 'date2 FILE', fileMemory: 'FILE' };

    it('replays the saved context of earlier turns so the history stays byte-identical', () => {
        const saved = new Map<string, TurnContext>([['u1', { memory: 'MEM1', dynamic: 'date1' }]]);
        const firstTurn = [user('one')];
        placeTurnContexts(firstTurn, ['u1'], saved, fresh);
        const secondTurn = [user('one'), assistant('ok'), user('two')];
        const placed = placeTurnContexts(secondTurn, ['u1', 'u2'], saved, fresh);
        expect(secondTurn[0]).toEqual(firstTurn[0]);
        expect(placed).toEqual({ context: { memory: 'MEM2', dynamic: 'date2 FILE' }, isNew: true });
    });

    it('keeps a continuing turn on its saved context', () => {
        const saved = new Map<string, TurnContext>([['u1', { memory: 'MEM1', dynamic: 'date1' }]]);
        const messages = [user('one'), assistant('calling a tool')];
        expect(placeTurnContexts(messages, ['u1'], saved, fresh)).toEqual({ context: saved.get('u1'), isNew: false });
        expect((messages[0].content as { text: string }[])[0].text).toBe('[Context: date1]\n\nMEM1');
    });

    it('does not repeat file memory or memories an earlier turn already carries', () => {
        const saved = new Map<string, TurnContext>([['u1', { memory: 'MEM2', dynamic: 'date1 FILE' }]]);
        const placed = placeTurnContexts([user('one'), assistant('ok'), user('two')], ['u1', 'u2'], saved, fresh);
        expect(placed?.context).toEqual({ memory: '', dynamic: 'date2 ' });
    });

    it('only touches the last user message when the pairing is unknown', () => {
        const saved = new Map<string, TurnContext>([['u1', { memory: '', dynamic: 'date1' }]]);
        const messages = [user('one'), assistant('ok'), user('two')];
        placeTurnContexts(messages, ['u0', 'u1', 'u2'], saved, fresh);
        expect(messages[0]).toEqual(user('one'));
    });
});
