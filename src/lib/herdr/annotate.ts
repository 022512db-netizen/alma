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

/**
 * Marking up a transcript image, where the chat has a composer to take it:
 * `open` brings up the annotate dialog; `chat` names the chat to the
 * lightbox, whose own annotate mode hands the result back here.
 */
export const AnnotateContext = createContext<{ open: (src: string) => void; chat: string } | null>(null);

/** What the lightbox sends back: the marked image as a data URL and the composer draft. */
export interface LightboxAnnotation {
    chat: string;
    image: string;
    draft: string;
}
