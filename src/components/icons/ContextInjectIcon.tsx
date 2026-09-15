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
        {/* A paragraph, ragged-right like real text, not a hamburger. */}
        <path d="M11 6h10" />
        <path d="M11 12h10" />
        <path d="M11 18h6" />
        {/* The arrow lands on the middle line with a one-unit breath before it. */}
        <path d="M2 12h6" />
        <path d="m5 9 3 3-3 3" />
    </svg>
);
