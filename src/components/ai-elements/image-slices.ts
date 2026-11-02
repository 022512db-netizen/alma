/**
 * How an attached image is cut down before upload.
 *
 * A normal image fits in 1024×1024. A long one (a scrolling screenshot, a
 * chat log) squeezed into that box came out a few dozen pixels wide, and no
 * model could read a word of it (X report: "长图无法被ocr"). Providers shrink
 * any one image whose long side passes ~1.5–2k px the same way, so a long
 * image is sent as a run of ordinary-shaped slices instead, each at a
 * readable width, overlapping a little so no line of text is cut in half.
 */

/** One slice: a source rectangle and the size it is drawn at. */
export interface ImageSlice {
    sx: number;
    sy: number;
    sw: number;
    sh: number;
    width: number;
    height: number;
}

const BOX = 1024;
/** Longer than this (long side / short side), an image is sliced. */
const SLICE_ASPECT = 2.5;
/** A slice's long side, drawn; 1024×1536 stays under every provider's own resize. */
const SLICE_LONG = 1536;
/** Drawn pixels each slice repeats from the one before it. */
const OVERLAP = 64;
const MAX_SLICES = 8;

export function planImageSlices(width: number, height: number): ImageSlice[] {
    const long = Math.max(width, height);
    const short = Math.min(width, height);
    if (short <= 0) return [];
    const vertical = height >= width;

    if (long / short <= SLICE_ASPECT) {
        const scale = Math.min(1, BOX / long);
        return [{ sx: 0, sy: 0, sw: width, sh: height, width: Math.round(width * scale), height: Math.round(height * scale) }];
    }

    // Short side at most 1024; past MAX_SLICES slices, smaller still.
    const step = SLICE_LONG - OVERLAP;
    let scale = Math.min(1, BOX / short);
    if (long * scale > SLICE_LONG + step * (MAX_SLICES - 1)) scale = (SLICE_LONG + step * (MAX_SLICES - 1)) / long;
    const drawnLong = long * scale;
    if (drawnLong <= SLICE_LONG) {
        return [{ sx: 0, sy: 0, sw: width, sh: height, width: Math.round(width * scale), height: Math.round(height * scale) }];
    }

    const count = Math.ceil((drawnLong - OVERLAP) / step);
    const slices: ImageSlice[] = [];
    for (let i = 0; i < count; i++) {
        // Spread evenly, so every seam overlaps the same (at least OVERLAP).
        const start = (i * (drawnLong - SLICE_LONG)) / (count - 1);
        const from = start / scale;
        const span = SLICE_LONG / scale;
        const drawnShort = Math.round(short * scale);
        slices.push(
            vertical
                ? { sx: 0, sy: from, sw: width, sh: span, width: drawnShort, height: SLICE_LONG }
                : { sx: from, sy: 0, sw: span, sh: height, width: SLICE_LONG, height: drawnShort }
        );
    }
    return slices;
}
