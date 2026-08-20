import { describe, expect, it } from 'vitest';
import { segmentUserText } from './userText';

describe('segmentUserText', () => {
    const skills = new Set(['browser', 'references']);

    it('returns a single text segment when there is nothing special', () => {
        expect(segmentUserText('just plain text', skills)).toEqual([{ type: 'text', content: 'just plain text' }]);
    });

    it('splits skill tokens and reference tokens in order', () => {
        const segs = segmentUserText('use <browser> on @[VPS](alma://host/h1) now', skills);
        expect(segs).toEqual([
            { type: 'text', content: 'use ' },
            { type: 'skill', content: 'browser' },
            { type: 'text', content: ' on ' },
            { type: 'ref', label: 'VPS', uri: 'alma://host/h1' },
            { type: 'text', content: ' now' },
        ]);
    });

    it('ignores <unknown> that is not an enabled skill', () => {
        expect(segmentUserText('a <notaskill> b', skills)).toEqual([{ type: 'text', content: 'a <notaskill> b' }]);
    });

    it('does not treat a < inside a reference uri as a skill token', () => {
        const segs = segmentUserText('@[x](alma://file/ws/a<b.ts)', skills);
        // The uri contains no literal <skill>, but even if it did the ref range wins.
        expect(segs.filter(s => s.type === 'ref')).toHaveLength(1);
    });

    it('handles adjacent tokens', () => {
        const segs = segmentUserText('@[a](alma://skill/browser)@[b](alma://host/h1)', skills);
        expect(segs.map(s => s.type)).toEqual(['ref', 'ref']);
    });
});
