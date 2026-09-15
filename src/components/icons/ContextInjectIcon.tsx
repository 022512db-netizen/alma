import type React from 'react';

/**
 * "Injected into the context": an arrow entering a block of text lines from
 * the left. Drawn on the lucide grid (24 viewBox, 2px round strokes) so it
 * sits next to lucide glyphs without looking foreign.
 */
export const ContextInjectIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        xmlns="http://www.w3.org/2000/svg"
        aria-hidden="true"
        {...props}
    >
        <path d="M10 5h11" />
        <path d="M10 12h11" />
        <path d="M10 19h11" />
        <path d="M2 12h5" />
        <path d="m4.5 9.5 2.5 2.5-2.5 2.5" />
    </svg>
);
