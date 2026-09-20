import type { SmallTextGenerator } from './extraction';

/**
 * Translate segments as one numbered batch so the model keeps them in
 * register; parsed back strictly (same count) or rejected. Segments the model
 * left empty fall back to the original so nothing on the page disappears.
 */
export async function translateSegments(segments: string[], target: string, generate: SmallTextGenerator): Promise<string[] | null> {
    const system = [
        `You translate user-selected passages into ${target} for in-place display.`,
        'Input: a JSON array of strings, one per paragraph, in order.',
        'Output: ONLY a JSON array of strings of the SAME length and order — each the translation of the input at that index.',
        'Translate faithfully and idiomatically; keep the register of the source. Keep code identifiers, file paths, URLs, numbers, product names and inline markup exactly as written.',
        `If a segment is already in ${target}, return it unchanged. Never add notes, never merge or split segments, no markdown fences.`,
    ].join(' ');
    const raw = await generate(system, JSON.stringify(segments));
    if (!raw) return null;
    const cleaned = raw
        .replace(/^```(?:json)?\s*/i, '')
        .replace(/```\s*$/, '')
        .trim();
    let parsed: unknown;
    try {
        parsed = JSON.parse(cleaned);
    } catch {
        const start = cleaned.indexOf('[');
        const end = cleaned.lastIndexOf(']');
        if (start === -1 || end <= start) return segments.length === 1 ? [cleaned] : null;
        try {
            parsed = JSON.parse(cleaned.slice(start, end + 1));
        } catch {
            return null;
        }
    }
    if (!Array.isArray(parsed) || parsed.length !== segments.length) return null;
    return parsed.map((t, i) => (typeof t === 'string' && t.trim() ? t : segments[i]));
}
