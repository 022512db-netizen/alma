import { memo, useEffect, useRef } from 'react';
import { cn } from '@/lib/utils';

/**
 * Codex-style image-generation placeholder.
 *
 * A fine dot grid rendered on <canvas>, lit by two soft radial "fields" that
 * drift diagonally across the grid in opposite directions. Each dot's opacity
 * is a smoothstep falloff from whichever field is nearer, combined and
 * gamma-curved — so the light appears to breathe organically over the matrix
 * instead of a flat shimmer. The wrapping `.alma-dot-field` div fades the whole
 * thing in/out and masks the corners on a diagonal (see index.css).
 *
 * Faithfully ported from the Codex desktop app's own generating-image animation.
 */

// Tuning constants — lifted verbatim from Codex so the motion reads identically.
const SPACING_BASE = 12; // logical px between dots (divided by DPR for the backing grid)
const DOT_RADIUS_FACTOR = 0.16;
const MIN_DOT_RADIUS = 0.55;
const ALPHA_CUTOFF = 0.03; // skip drawing dots fainter than this
const FIELD_SIZE_SCALE = 0.78;
const FIELD1_WEIGHT = 1.2;
const FIELD2_WEIGHT = 0.82;
const FIELD_POWER = 1.18;
const DURATION_SCALE = 1.2;
const FRAME_INTERVAL = 1000 / 30; // cap at ~30fps — plenty for this drift
const BASE_DURATIONS = {
    offsetX1: 4500,
    offsetY1: 6330,
    offsetX2: 5600,
    offsetY2: 5750,
    fieldSize1: 3600,
    fieldSize2: 2400,
};

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
const smoothstep = (edge0: number, edge1: number, x: number) => {
    const t = clamp01((x - edge0) / (edge1 - edge0));
    return t * t * (3 - 2 * t);
};
// 0→1→0 ping-pong over each unit interval.
const triangle = (v: number) => {
    const t = v % 1;
    return t <= 0.5 ? t * 2 : 2 - t * 2;
};
const smoother = (v: number) => v * v * (3 - 2 * v);
const easeInOutCubic = (v: number) => (v < 0.5 ? 4 * v * v * v : 1 - Math.pow(-2 * v + 2, 3) / 2);
const lerp = (a: number, b: number, t: number) => a + (b - a) * t;
const rand = (a: number, b: number) => a + Math.random() * (b - a);

interface DotFieldGrid {
    width: number;
    height: number;
    dpr: number;
    spacing: number;
    xPositions: Float32Array;
    yPositions: Float32Array;
    xNormals: Float32Array;
    yNormals: Float32Array;
}

/** Drives the <canvas> dot field for the lifetime of the element. */
function runDotField(host: HTMLDivElement, canvas: HTMLCanvasElement) {
    const ctx = canvas.getContext('2d');
    if (!ctx) return () => {};

    const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;
    const TWO_PI = Math.PI * 2;
    // The canvas samples the host's resolved text color, so it tracks the theme.
    const color = getComputedStyle(host).color || 'white';

    // Each mount gets its own randomized speeds, phases and travel bounds so no
    // two placeholders animate in lockstep.
    const dur = (v: number) => v * DURATION_SCALE * rand(1, 1.35);
    const durations = {
        offsetX1: dur(BASE_DURATIONS.offsetX1),
        offsetY1: dur(BASE_DURATIONS.offsetY1),
        offsetX2: dur(BASE_DURATIONS.offsetX2),
        offsetY2: dur(BASE_DURATIONS.offsetY2),
        fieldSize1: dur(BASE_DURATIONS.fieldSize1),
        fieldSize2: dur(BASE_DURATIONS.fieldSize2),
    };
    const phases = {
        offsetX1: Math.random(),
        offsetY1: Math.random(),
        offsetX2: Math.random(),
        offsetY2: Math.random(),
        fieldSize1: Math.random(),
        fieldSize2: Math.random(),
    };
    // Field 1 drifts top-left → bottom-right, field 2 the opposite way.
    const bounds = {
        x1Start: rand(0.1, 0.32),
        x1End: rand(0.68, 0.9),
        y1Start: rand(0.1, 0.32),
        y1End: rand(0.68, 0.9),
        x2Start: rand(0.68, 0.9),
        x2End: rand(0.1, 0.32),
        y2Start: rand(0.68, 0.9),
        y2End: rand(0.1, 0.32),
    };
    const fieldSizeRange = {
        firstStart: rand(0.42, 0.52),
        firstEnd: rand(0.62, 0.75),
        secondStart: rand(0.5, 0.62),
        secondEnd: rand(0.74, 0.9),
    };

    let raf: number | null = null;
    let lastFrame = 0;
    let startTime: number | null = null;
    let dirty = true;
    let grid: DotFieldGrid | null = null;

    const buildGrid = () => {
        const rect = host.getBoundingClientRect();
        const width = Math.max(0, Math.floor(rect.width));
        const height = Math.max(0, Math.floor(rect.height));
        if (width === 0 || height === 0) {
            grid = null;
            dirty = false;
            return;
        }
        const dpr = Math.max(1, window.devicePixelRatio || 1);
        const backingW = Math.floor(width * dpr);
        const backingH = Math.floor(height * dpr);
        if (canvas.width !== backingW || canvas.height !== backingH) {
            canvas.width = backingW;
            canvas.height = backingH;
        }
        const spacing = Math.max(1, SPACING_BASE / dpr);
        const cols = Math.max(1, Math.floor(width / spacing));
        const rows = Math.max(1, Math.floor(height / spacing));
        const offsetX = (width - (cols - 1) * spacing) * 0.5;
        const offsetY = (height - (rows - 1) * spacing) * 0.5;
        const xPositions = new Float32Array(cols);
        const yPositions = new Float32Array(rows);
        const xNormals = new Float32Array(cols);
        const yNormals = new Float32Array(rows);
        for (let i = 0; i < cols; i += 1) {
            xPositions[i] = offsetX + i * spacing;
            xNormals[i] = cols === 1 ? 0.5 : i / (cols - 1);
        }
        for (let j = 0; j < rows; j += 1) {
            yPositions[j] = offsetY + j * spacing;
            yNormals[j] = rows === 1 ? 0.5 : j / (rows - 1);
        }
        grid = { width, height, dpr, spacing, xPositions, yPositions, xNormals, yNormals };
        dirty = false;
    };

    const frame = (now: number) => {
        if (!reduced && lastFrame !== 0 && now - lastFrame < FRAME_INTERVAL) {
            raf = requestAnimationFrame(frame);
            return;
        }
        lastFrame = now;
        if (startTime == null) startTime = now;
        if (dirty || grid == null) buildGrid();
        if (grid == null) {
            raf = null;
            return;
        }

        const elapsed = now - startTime;
        const wave = (duration: number, phase: number) => triangle(elapsed / duration + phase);

        const cx1 = lerp(bounds.x1Start, bounds.x1End, easeInOutCubic(wave(durations.offsetX1, phases.offsetX1)));
        const cy1 = lerp(bounds.y1Start, bounds.y1End, smoother(wave(durations.offsetY1, phases.offsetY1)));
        const cx2 = lerp(bounds.x2Start, bounds.x2End, easeInOutCubic(wave(durations.offsetX2, phases.offsetX2)));
        const cy2 = lerp(bounds.y2Start, bounds.y2End, smoother(wave(durations.offsetY2, phases.offsetY2)));
        const fieldSize1 = FIELD_SIZE_SCALE * lerp(fieldSizeRange.firstStart, fieldSizeRange.firstEnd, smoother(wave(durations.fieldSize1, phases.fieldSize1)));
        const fieldSize2 =
            FIELD_SIZE_SCALE * lerp(fieldSizeRange.secondStart, fieldSizeRange.secondEnd, smoother(wave(durations.fieldSize2, phases.fieldSize2)));

        ctx.save();
        ctx.setTransform(grid.dpr, 0, 0, grid.dpr, 0, 0);
        ctx.clearRect(0, 0, grid.width, grid.height);
        ctx.fillStyle = color;
        const dotRadius = Math.max(MIN_DOT_RADIUS, grid.spacing * 0.5 * DOT_RADIUS_FACTOR);

        for (let j = 0; j < grid.yPositions.length; j += 1) {
            const ty = grid.yPositions[j];
            const ny = grid.yNormals[j];
            for (let i = 0; i < grid.xPositions.length; i += 1) {
                const tx = grid.xPositions[i];
                const nx = grid.xNormals[i];
                const f1 = 1 - smoothstep(0, fieldSize1, Math.hypot(nx - cx1, ny - cy1));
                const f2 = 1 - smoothstep(0, fieldSize2, Math.hypot(nx - cx2, ny - cy2));
                const alpha = Math.pow(clamp01(f1 * FIELD1_WEIGHT + f2 * FIELD2_WEIGHT), FIELD_POWER);
                if (alpha <= ALPHA_CUTOFF) continue;
                ctx.globalAlpha = alpha;
                ctx.beginPath();
                ctx.moveTo(tx + dotRadius, ty);
                ctx.arc(tx, ty, dotRadius, 0, TWO_PI);
                ctx.fill();
            }
        }
        ctx.restore();
        // Reduced motion: draw a single static frame and stop.
        raf = reduced ? null : requestAnimationFrame(frame);
    };

    const resizeObserver = new ResizeObserver(() => {
        dirty = true;
        if (raf == null) raf = requestAnimationFrame(frame);
    });
    resizeObserver.observe(host);
    raf = requestAnimationFrame(frame);

    return () => {
        if (raf != null) cancelAnimationFrame(raf);
        resizeObserver.disconnect();
    };
}

interface ImageGenerationPlaceholderProps {
    className?: string;
    /** Accessible label announced to screen readers. */
    ariaLabel?: string;
}

export const ImageGenerationPlaceholder = memo(function ImageGenerationPlaceholder({
    className = 'w-full max-w-[320px]',
    ariaLabel = 'Generating image…',
}: ImageGenerationPlaceholderProps) {
    const hostRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);

    useEffect(() => {
        const host = hostRef.current;
        const canvas = canvasRef.current;
        if (!host || !canvas) return;
        return runDotField(host, canvas);
    }, []);

    return (
        <div aria-busy aria-label={ariaLabel} className={cn('relative aspect-square overflow-hidden rounded-3xl bg-muted/40', className)}>
            <div ref={hostRef} className="alma-dot-field">
                <canvas ref={canvasRef} aria-hidden className="block h-full w-full" />
            </div>
        </div>
    );
});
