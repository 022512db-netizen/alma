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

/**
 * The counters are seven-segment displays, not text.
 *
 * Monospace digits on black were standing in, and next to the real thing the
 * difference is the whole character of the panel: the original lights three
 * segments of a figure eight and leaves the other four sitting there in dark
 * red, so you can always see the shape of the 8 behind whatever is showing.
 */
const SEGMENTS: Record<string, string> = {
    '0': 'abcdef',
    '1': 'bc',
    '2': 'abdeg',
    '3': 'abcdg',
    '4': 'bcfg',
    '5': 'acdfg',
    '6': 'acdefg',
    '7': 'abc',
    '8': 'abcdefg',
    '9': 'abcdfg',
    '-': 'g',
    ' ': '',
};

const ON = '#ff0000';
const OFF = '#3b0000';

/** Horizontal segments are 7 wide, verticals 7 tall, on a 13 × 23 face. */
const SEG_SHAPES: Record<string, string> = {
    a: 'M3 2 L10 2 L8.5 3.5 L4.5 3.5 Z',
    b: 'M10.5 2.5 L10.5 10 L9 11 L9 4 Z',
    c: 'M10.5 12.5 L10.5 20 L9 19 L9 13.5 Z',
    d: 'M3 20.5 L10 20.5 L8.5 19 L4.5 19 Z',
    e: 'M2.5 12.5 L2.5 20 L4 19 L4 13.5 Z',
    f: 'M2.5 2.5 L2.5 10 L4 11 L4 4 Z',
    g: 'M3 11.25 L10 11.25 L8.5 12.5 L4.5 12.5 Z M3 11.25 L4.5 10 L8.5 10 L10 11.25 Z',
};

export function SevenSegment({ text }: { text: string }) {
    return (
        <div style={{ display: 'flex', background: '#000', padding: '1px 2px', gap: 1 }}>
            {text.split('').map((ch, i) => {
                const lit = SEGMENTS[ch] ?? '';
                return (
                    <svg key={i} width={13} height={23} viewBox="0 0 13 23" aria-hidden="true">
                        {Object.entries(SEG_SHAPES).map(([name, d]) => (
                            <path key={name} d={d} fill={lit.includes(name) ? ON : OFF} />
                        ))}
                    </svg>
                );
            })}
        </div>
    );
}

/**
 * The program icon, which is not the board's mine.
 *
 * On the board a mine is a flat black silhouette. The icon in the title bar is
 * the shaded version: a grey ball with a white glint and a dark underside, so
 * it reads against navy where a solid black shape would just be a hole.
 */
export function MineAppIcon({ size = 16 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 16 16" style={px} aria-hidden="true">
            <rect x="7" y="1.5" width="2" height="13" fill="#000" />
            <rect x="1.5" y="7" width="13" height="2" fill="#000" />
            <rect x="3" y="3" width="2" height="2" fill="#000" transform="rotate(45 4 4)" />
            <rect x="11" y="11" width="2" height="2" fill="#000" transform="rotate(45 12 12)" />
            <rect x="11" y="3" width="2" height="2" fill="#000" transform="rotate(45 12 4)" />
            <rect x="3" y="11" width="2" height="2" fill="#000" transform="rotate(45 4 12)" />
            <circle cx="8" cy="8" r="5" fill="#808080" stroke="#000" strokeWidth="1" />
            <path d="M8 3.2 A4.8 4.8 0 0 1 12.8 8 A4.8 4.8 0 0 0 8 12.8 Z" fill="#404040" />
            <rect x="5.4" y="5.4" width="2.2" height="2.2" fill="#fff" />
        </svg>
    );
}

/** A mine crossed out in red: the flag you got wrong, once the game is over. */
export function WrongFlagIcon({ size = 16 }: { size?: number }) {
    return (
        <span style={{ position: 'relative', display: 'grid', placeItems: 'center' }}>
            <MineIcon size={size} />
            <svg width={size} height={size} viewBox="0 0 16 16" style={{ position: 'absolute' }} aria-hidden="true">
                <path d="M2 2 L14 14 M14 2 L2 14" stroke="#f00" strokeWidth="2" />
            </svg>
        </span>
    );
}
