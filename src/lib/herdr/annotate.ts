// What a marked-up image says to a herdr agent, written into the composer
// beside the image. The same text as the iOS client's
// ImageEditInstruction.draft: a header, one line per labelled mark, then the
// note. No machine directive: an agent may fix code, not repaint the picture.

import { createContext } from 'react';

const CIRCLED = '①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳';

export const circled = (n: number) => (n >= 1 && n <= 20 ? CIRCLED[n - 1] : `${n}.`);

export function annotationDraft(header: string, marks: { index: number; label: string }[], note: string): string {
    const lines = marks.flatMap(m => (m.label.trim() ? [`${circled(m.index)} ${m.label.trim()}`] : []));
    const parts: string[] = [];
    if (lines.length) parts.push([header, ...lines].join('\n'));
    if (note.trim()) parts.push(note.trim());
    return parts.join('\n\n');
}

/** Opens the composer's annotate dialog on a transcript image; null where there is no composer. */
export const AnnotateContext = createContext<((src: string) => void) | null>(null);
