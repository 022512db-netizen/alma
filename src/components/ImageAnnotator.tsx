import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';

// Drawing primitives. All coordinates are NORMALIZED to [0,1] against the image's natural
// size, so the same shapes render crisply at any display size and flatten losslessly onto the
// full-resolution image.
export type AnnotationTool = 'brush' | 'rect' | 'ellipse' | 'arrow' | 'text';

interface Point {
    x: number;
    y: number;
}

type Shape =
    | { type: 'brush'; color: string; width: number; points: Point[] }
    | { type: 'rect'; color: string; width: number; a: Point; b: Point }
    | { type: 'ellipse'; color: string; width: number; a: Point; b: Point }
    | { type: 'arrow'; color: string; width: number; a: Point; b: Point }
    | { type: 'text'; color: string; size: number; at: Point; text: string };

export interface ImageAnnotatorHandle {
    /** Composite image + annotations into a PNG data URL at the image's natural resolution. */
    flatten: () => string | null;
    undo: () => void;
    redo: () => void;
    clear: () => void;
    /** True when there is at least one annotation drawn. */
    hasAnnotations: () => boolean;
}

interface ImageAnnotatorProps {
    imageUrl: string;
    tool: AnnotationTool;
    color: string;
    /** Stroke width as a fraction of the image's smaller side (keeps strokes scale-stable). */
    strokeScale?: number;
    onChange?: (state: { canUndo: boolean; canRedo: boolean; hasAnnotations: boolean }) => void;
    className?: string;
}

const MAX_CANVAS_SIDE = 2200; // cap internal resolution for draw performance on huge images

// Draw a single shape onto a context whose coordinate space is the canvas pixel size.
function drawShape(ctx: CanvasRenderingContext2D, shape: Shape, w: number, h: number) {
    ctx.strokeStyle = shape.type === 'text' ? shape.color : shape.color;
    ctx.fillStyle = shape.color;
    ctx.lineJoin = 'round';
    ctx.lineCap = 'round';
    const px = (p: Point) => ({ x: p.x * w, y: p.y * h });

    if (shape.type === 'brush') {
        if (shape.points.length === 0) return;
        ctx.lineWidth = shape.width;
        ctx.beginPath();
        shape.points.forEach((p, i) => {
            const { x, y } = px(p);
            if (i === 0) ctx.moveTo(x, y);
            else ctx.lineTo(x, y);
        });
        ctx.stroke();
        return;
    }
    if (shape.type === 'rect') {
        const a = px(shape.a);
        const b = px(shape.b);
        ctx.lineWidth = shape.width;
        ctx.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
        return;
    }
    if (shape.type === 'ellipse') {
        const a = px(shape.a);
        const b = px(shape.b);
        ctx.lineWidth = shape.width;
        ctx.beginPath();
        ctx.ellipse((a.x + b.x) / 2, (a.y + b.y) / 2, Math.abs(b.x - a.x) / 2, Math.abs(b.y - a.y) / 2, 0, 0, Math.PI * 2);
        ctx.stroke();
        return;
    }
    if (shape.type === 'arrow') {
        const a = px(shape.a);
        const b = px(shape.b);
        ctx.lineWidth = shape.width;
        ctx.beginPath();
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
        ctx.stroke();
        // arrow head
        const angle = Math.atan2(b.y - a.y, b.x - a.x);
        const head = Math.max(shape.width * 3.5, 10);
        ctx.beginPath();
        ctx.moveTo(b.x, b.y);
        ctx.lineTo(b.x - head * Math.cos(angle - Math.PI / 6), b.y - head * Math.sin(angle - Math.PI / 6));
        ctx.lineTo(b.x - head * Math.cos(angle + Math.PI / 6), b.y - head * Math.sin(angle + Math.PI / 6));
        ctx.closePath();
        ctx.fill();
        return;
    }
    if (shape.type === 'text') {
        const at = px(shape.at);
        ctx.font = `600 ${shape.size}px ui-sans-serif, system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif`;
        ctx.textBaseline = 'top';
        // legibility plate behind the text
        const metrics = ctx.measureText(shape.text);
        const pad = shape.size * 0.3;
        ctx.fillStyle = 'rgba(0,0,0,0.55)';
        ctx.fillRect(at.x - pad, at.y - pad, metrics.width + pad * 2, shape.size + pad * 2);
        ctx.fillStyle = shape.color;
        ctx.fillText(shape.text, at.x, at.y);
    }
}

export const ImageAnnotator = forwardRef<ImageAnnotatorHandle, ImageAnnotatorProps>(function ImageAnnotator(
    { imageUrl, tool, color, strokeScale = 0.006, onChange, className },
    ref
) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const imgRef = useRef<HTMLImageElement | null>(null);
    const [natural, setNatural] = useState<{ w: number; h: number } | null>(null);
    const shapesRef = useRef<Shape[]>([]);
    const redoRef = useRef<Shape[]>([]);
    // A draft is only ever a brush/rect/ellipse/arrow — text is committed immediately via the
    // inline input, never dragged — so it carries the a/b geometry those shapes share.
    const draftRef = useRef<Exclude<Shape, { type: 'text' }> | null>(null);
    const drawingRef = useRef(false);
    const [textInput, setTextInput] = useState<{ at: Point; left: number; top: number; value: string } | null>(null);

    const emitChange = useCallback(() => {
        onChange?.({ canUndo: shapesRef.current.length > 0, canRedo: redoRef.current.length > 0, hasAnnotations: shapesRef.current.length > 0 });
    }, [onChange]);

    // Composite the image + every committed shape (+ the in-progress draft) onto the canvas.
    const repaint = useCallback(() => {
        const canvas = canvasRef.current;
        const img = imgRef.current;
        if (!canvas || !img || !natural) return;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        ctx.clearRect(0, 0, canvas.width, canvas.height);
        ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
        const all = draftRef.current ? [...shapesRef.current, draftRef.current] : shapesRef.current;
        for (const s of all) drawShape(ctx, s, canvas.width, canvas.height);
    }, [natural]);

    // Load the source image and size the canvas to its natural resolution (capped).
    useEffect(() => {
        let cancelled = false;
        const img = new Image();
        img.crossOrigin = 'anonymous';
        img.onload = () => {
            if (cancelled) return;
            imgRef.current = img;
            const ratio = Math.min(1, MAX_CANVAS_SIDE / Math.max(img.naturalWidth, img.naturalHeight));
            setNatural({ w: Math.round(img.naturalWidth * ratio), h: Math.round(img.naturalHeight * ratio) });
            shapesRef.current = [];
            redoRef.current = [];
            draftRef.current = null;
            emitChange();
        };
        img.src = imageUrl;
        return () => {
            cancelled = true;
        };
    }, [imageUrl, emitChange]);

    useEffect(() => {
        if (natural) repaint();
    }, [natural, repaint]);

    const strokeWidth = natural ? Math.max(2, Math.round(Math.min(natural.w, natural.h) * strokeScale)) : 3;
    const textSize = natural ? Math.max(14, Math.round(Math.min(natural.w, natural.h) * 0.04)) : 24;

    // Map a pointer event to normalized [0,1] image coordinates.
    const toNorm = useCallback((e: { clientX: number; clientY: number }): Point | null => {
        const canvas = canvasRef.current;
        if (!canvas) return null;
        const rect = canvas.getBoundingClientRect();
        const x = (e.clientX - rect.left) / rect.width;
        const y = (e.clientY - rect.top) / rect.height;
        return { x: Math.min(1, Math.max(0, x)), y: Math.min(1, Math.max(0, y)) };
    }, []);

    const commit = useCallback(
        (shape: Shape) => {
            shapesRef.current = [...shapesRef.current, shape];
            redoRef.current = [];
            draftRef.current = null;
            repaint();
            emitChange();
        },
        [repaint, emitChange]
    );

    const handlePointerDown = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            if (textInput) return;
            const p = toNorm(e);
            if (!p) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            if (tool === 'text') {
                const rect = e.currentTarget.getBoundingClientRect();
                setTextInput({ at: p, left: e.clientX - rect.left, top: e.clientY - rect.top, value: '' });
                return;
            }
            drawingRef.current = true;
            if (tool === 'brush') draftRef.current = { type: 'brush', color, width: strokeWidth, points: [p] };
            else draftRef.current = { type: tool, color, width: strokeWidth, a: p, b: p };
            repaint();
        },
        [tool, color, strokeWidth, toNorm, repaint, textInput]
    );

    const handlePointerMove = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            if (!drawingRef.current || !draftRef.current) return;
            const p = toNorm(e);
            if (!p) return;
            const d = draftRef.current;
            if (d.type === 'brush') d.points.push(p);
            else d.b = p;
            repaint();
        },
        [toNorm, repaint]
    );

    const handlePointerUp = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            if (!drawingRef.current || !draftRef.current) return;
            drawingRef.current = false;
            const d = draftRef.current;
            // discard degenerate (zero-size) shapes
            const tiny = d.type !== 'brush' && Math.abs(d.a.x - d.b.x) < 0.004 && Math.abs(d.a.y - d.b.y) < 0.004;
            const emptyBrush = d.type === 'brush' && d.points.length < 2;
            if (tiny || emptyBrush) {
                draftRef.current = null;
                repaint();
                return;
            }
            commit(d);
            e.currentTarget.releasePointerCapture(e.pointerId);
        },
        [commit, repaint]
    );

    const confirmText = useCallback(() => {
        if (!textInput) return;
        const value = textInput.value.trim();
        if (value) commit({ type: 'text', color, size: textSize, at: textInput.at, text: value });
        setTextInput(null);
    }, [textInput, color, textSize, commit]);

    useImperativeHandle(
        ref,
        () => ({
            flatten: () => {
                const canvas = canvasRef.current;
                if (!canvas || !natural) return null;
                repaint(); // ensure no draft artifacts
                try {
                    return canvas.toDataURL('image/png');
                } catch {
                    return null;
                }
            },
            undo: () => {
                const last = shapesRef.current[shapesRef.current.length - 1];
                if (!last) return;
                shapesRef.current = shapesRef.current.slice(0, -1);
                redoRef.current = [...redoRef.current, last];
                repaint();
                emitChange();
            },
            redo: () => {
                const next = redoRef.current[redoRef.current.length - 1];
                if (!next) return;
                redoRef.current = redoRef.current.slice(0, -1);
                shapesRef.current = [...shapesRef.current, next];
                repaint();
                emitChange();
            },
            clear: () => {
                if (shapesRef.current.length === 0) return;
                redoRef.current = [...shapesRef.current.slice().reverse(), ...redoRef.current];
                shapesRef.current = [];
                draftRef.current = null;
                repaint();
                emitChange();
            },
            hasAnnotations: () => shapesRef.current.length > 0,
        }),
        [natural, repaint, emitChange]
    );

    return (
        <div className={className} style={{ position: 'relative', display: 'inline-flex', maxWidth: '100%', maxHeight: '100%' }}>
            <canvas
                ref={canvasRef}
                width={natural?.w || 1}
                height={natural?.h || 1}
                onPointerDown={handlePointerDown}
                onPointerMove={handlePointerMove}
                onPointerUp={handlePointerUp}
                style={{
                    maxWidth: '100%',
                    maxHeight: '100%',
                    objectFit: 'contain',
                    borderRadius: 8,
                    touchAction: 'none',
                    cursor: tool === 'text' ? 'text' : 'crosshair',
                    display: natural ? 'block' : 'none',
                }}
            />
            {textInput && (
                <input
                    autoFocus
                    value={textInput.value}
                    onChange={e => setTextInput({ ...textInput, value: e.target.value })}
                    onBlur={confirmText}
                    onKeyDown={e => {
                        if (e.key === 'Enter') confirmText();
                        else if (e.key === 'Escape') setTextInput(null);
                    }}
                    placeholder="输入标签…"
                    style={{
                        position: 'absolute',
                        left: textInput.left,
                        top: textInput.top,
                        zIndex: 20,
                        background: 'rgba(0,0,0,0.7)',
                        color,
                        border: `1px solid ${color}`,
                        borderRadius: 4,
                        padding: '2px 6px',
                        fontSize: 14,
                        outline: 'none',
                        minWidth: 120,
                    }}
                />
            )}
        </div>
    );
});
