/**
 * The board's three pictures, drawn rather than lifted.
 *
 * Emoji were standing in for these, and in a 16px silver window they read as
 * someone else's artwork pasted into 1998 — colourful, rounded, anti-aliased,
 * wrong. These are drawn here in the original's own terms: a 16×16 grid,
 * crisp edges, no gradients, the flat palette the era had. Microsoft's actual
 * bitmaps are their artwork, so this reproduces the look, not the file.
 */

const px = { shapeRendering: 'crispEdges' as const };

/** The mine: black ball, four spikes, one square of white for the glint. */
export function MineIcon({ size = 16 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 16 16" style={px} aria-hidden="true">
            <rect x="7" y="2.5" width="2" height="11" fill="#000" />
            <rect x="2.5" y="7" width="11" height="2" fill="#000" />
            <rect x="3.5" y="3.5" width="1.6" height="1.6" fill="#000" transform="rotate(45 4.3 4.3)" />
            <rect x="10.9" y="10.9" width="1.6" height="1.6" fill="#000" transform="rotate(45 11.7 11.7)" />
            <rect x="10.9" y="3.5" width="1.6" height="1.6" fill="#000" transform="rotate(45 11.7 4.3)" />
            <rect x="3.5" y="10.9" width="1.6" height="1.6" fill="#000" transform="rotate(45 4.3 11.7)" />
            <circle cx="8" cy="8" r="4.8" fill="#000" />
            <rect x="5.2" y="5.2" width="2" height="2" fill="#fff" />
        </svg>
    );
}

/** The flag: red pennant, black staff, black footing. */
export function FlagIcon({ size = 16 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 16 16" style={px} aria-hidden="true">
            <path d="M8 3 L3 6 L8 9 Z" fill="#f00" />
            <rect x="8" y="3" width="1" height="8" fill="#000" />
            <rect x="5" y="11" width="7" height="1" fill="#000" />
            <rect x="4" y="12" width="9" height="2" fill="#000" />
        </svg>
    );
}

export type FaceMood = 'smile' | 'gasp' | 'dead' | 'cool';

/** The face on the button: yellow, outlined, and never subtle about the news. */
export function FaceIcon({ mood, size = 17 }: { mood: FaceMood; size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="8" cy="8" r="6.5" fill="#ff0" stroke="#000" strokeWidth="1" />
            {mood === 'dead' ? (
                <>
                    <path d="M4 4.5 L6.6 7.1 M6.6 4.5 L4 7.1" stroke="#000" strokeWidth="1" />
                    <path d="M9.4 4.5 L12 7.1 M12 4.5 L9.4 7.1" stroke="#000" strokeWidth="1" />
                    <path d="M5 12 Q8 9 11 12" stroke="#000" strokeWidth="1.2" fill="none" />
                </>
            ) : mood === 'cool' ? (
                <>
                    <rect x="2.5" y="5" width="11" height="3" fill="#000" />
                    <rect x="1.5" y="4.6" width="13" height="1" fill="#000" />
                    <path d="M5 10.5 Q8 13 11 10.5" stroke="#000" strokeWidth="1.2" fill="none" />
                </>
            ) : mood === 'gasp' ? (
                <>
                    <rect x="4.6" y="5" width="1.8" height="2.4" fill="#000" />
                    <rect x="9.6" y="5" width="1.8" height="2.4" fill="#000" />
                    <circle cx="8" cy="11" r="2" fill="#000" />
                </>
            ) : (
                <>
                    <rect x="4.6" y="5.4" width="1.8" height="2.2" fill="#000" />
                    <rect x="9.6" y="5.4" width="1.8" height="2.2" fill="#000" />
                    <path d="M5 10 Q8 12.6 11 10" stroke="#000" strokeWidth="1.2" fill="none" />
                </>
            )}
        </svg>
    );
}
