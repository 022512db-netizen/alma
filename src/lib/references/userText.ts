/**
 * Segment a persisted user message for display: plain markdown runs, `<skill>`
 * badges, and `@[label](alma://…)` reference chips. Shared by the chat bubble
 * and the new-chat preview bubble so the hand-off renders identically.
 */
import { extractInlineReferences } from './core';

export type UserTextSegment = { type: 'text'; content: string } | { type: 'skill'; content: string } | { type: 'ref'; label: string; uri: string };

export function segmentUserText(content: string, skillNames: ReadonlySet<string>): UserTextSegment[] {
    const refs = content.includes('](alma://') ? extractInlineReferences(content) : [];
    const hasSkills = skillNames.size > 0 && content.includes('<');
    if (refs.length === 0 && !hasSkills) return [{ type: 'text', content }];

    // Collect all marker ranges, then walk them in order.
    const markers: Array<{ start: number; end: number; seg: UserTextSegment }> = refs.map(r => ({
        start: r.start,
        end: r.end,
        seg: { type: 'ref', label: r.label, uri: r.ref.uri },
    }));
    if (hasSkills) {
        const regex = /<([^>\n]+)>/g;
        let m: RegExpExecArray | null;
        while ((m = regex.exec(content)) !== null) {
            const name = m[1];
            if (!skillNames.has(name)) continue;
            const start = m.index;
            const end = start + m[0].length;
            // Skip a `<…>` that sits inside a reference token (label text cannot contain them, but the uri could).
            if (markers.some(x => start >= x.start && end <= x.end)) continue;
            markers.push({ start, end, seg: { type: 'skill', content: name } });
        }
        markers.sort((a, b) => a.start - b.start);
    }
    const out: UserTextSegment[] = [];
    let cursor = 0;
    for (const mk of markers) {
        if (mk.start > cursor) out.push({ type: 'text', content: content.slice(cursor, mk.start) });
        out.push(mk.seg);
        cursor = mk.end;
    }
    if (cursor < content.length) out.push({ type: 'text', content: content.slice(cursor) });
    return out.length ? out : [{ type: 'text', content }];
}
