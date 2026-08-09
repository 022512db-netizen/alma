/**
 * The element-pick card carries a thumbnail of what the user marked — and the
 * card's JSON rides inside the message content that is sent to the model.
 *
 * So the thumbnail may only ever be a URL. A base64 image here would be
 * re-sent with every turn of the conversation, costing real tokens for a
 * picture only the user ever looks at.
 */

import { describe, expect, it } from 'vitest';
import { buildElementPickMessage, PICKED_ELEMENTS_MARKER, type PickedElementItem } from './elementPick';

const item = (over: Partial<PickedElementItem> = {}): PickedElementItem => ({
    element: {
        kind: 'element',
        tag: 'h1',
        selector: 'main > h1',
        rect: { x: 10, y: 20, width: 102, height: 28 },
    } as PickedElementItem['element'],
    message: '3D 化',
    ...over,
});

/** Pull the card payload back out of the built message. */
function cardOf(content: string) {
    const line = content.split('\n').find(l => l.includes(PICKED_ELEMENTS_MARKER))!;
    const json = line.slice(line.indexOf(PICKED_ELEMENTS_MARKER) + PICKED_ELEMENTS_MARKER.length).replace('</system-reminder>', '');
    return JSON.parse(json).els[0];
}

describe('element pick card thumbnails', () => {
    it('carries an uploaded thumbnail URL through to the card', () => {
        const { content } = buildElementPickMessage({ items: [item({ cardShot: 'http://localhost:23001/api/gallery-cache/abc.png' })] });
        expect(cardOf(content).sh).toBe('http://localhost:23001/api/gallery-cache/abc.png');
    });

    it('refuses to put a base64 thumbnail into the message the model receives', () => {
        const base64 = `data:image/png;base64,${'A'.repeat(5000)}`;
        const { content } = buildElementPickMessage({ items: [item({ cardShot: base64 })] });

        expect(cardOf(content).sh).toBeUndefined();
        expect(content).not.toContain('data:image/png;base64');
        // And the whole message stays small — the point of the rule.
        expect(content.length).toBeLessThan(2000);
    });

    it('still describes the pick when there is no thumbnail at all', () => {
        const { content } = buildElementPickMessage({ items: [item()] });
        const card = cardOf(content);

        expect(card.sh).toBeUndefined();
        expect(card.b).toBe('102×28');
        expect(card.n).toBe('3D 化');
        expect(card.t).toBe('h1');
    });
});
