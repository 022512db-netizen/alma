import { describe, expect, it } from 'vitest';
import { placeTurnContexts } from '../turnContext';
import { referenceContextBlocks } from './context';

const rules = 'How to use references:\n- Each card is a pointer.\n- Resolve it for more.';
const block = (cards: string): string => `<referenced_objects>\n${rules}\n\n${cards}\n</referenced_objects>`;

describe('the references of a turn', () => {
    it('are the rules and the cards', () => {
        expect(referenceContextBlocks(block('Mentioned now:\n\n[thread] A'))).toEqual([
            `<reference_rules>\n${rules}\n</reference_rules>`,
            '<referenced_objects>\nMentioned now:\n\n[thread] A\n</referenced_objects>',
        ]);
    });

    it('stay whole when they are not in that form', () => {
        expect(referenceContextBlocks('<referenced_objects>\nnothing\n</referenced_objects>')).toEqual([
            '<referenced_objects>\nnothing\n</referenced_objects>',
        ]);
    });

    it('say the rules once a thread and the cards again when they change', () => {
        const saved = new Map<string, { memory: string; dynamic: string }>();
        const ids: string[] = [];
        const said = (id: string, cards: string): string => {
            ids.push(id);
            const placed = placeTurnContexts(
                ids.map(i => ({ role: 'user' as const, content: `message ${i}` })),
                ids,
                saved,
                { memory: '', dynamic: 'the time', fileMemory: '', once: referenceContextBlocks(block(cards)) }
            );
            saved.set(id, placed!.context);
            return placed!.context.dynamic;
        };
        const first = said('u1', 'A');
        expect(first).toContain('<reference_rules>');
        expect(first).toContain('<referenced_objects>\nA\n');
        expect(said('u2', 'A')).toBe('the time');
        const third = said('u3', 'A, B');
        expect(third).not.toContain('<reference_rules>');
        expect(third).toContain('<referenced_objects>\nA, B\n');
    });
});
