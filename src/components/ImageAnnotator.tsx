import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';

// Drawing primitives. Coordinates are NORMALIZED to [0,1] against the image's natural size, so
// the same shapes render crisply at any display size and flatten losslessly onto the full image.
export type AnnotationTool = 'brush' | 'rect' | 'ellipse' | 'arrow';

interface Point {
    x: number;
    y: number;
}

// Each shape is a numbered REGION carrying its own per-region instruction (`label`). The number
// badge is drawn on the image so the model can map "区域②" in the prompt to the marked spot.
type Geometry =
    | { type: 'brush'; points: Point[] }
    | { type: 'rect'; a: Point; b: Point }
    | { type: 'ellipse'; a: Point; b: Point }
    | { type: 'arrow'; a: Point; b: Point };
type Region = Geometry & { id: string; index: number; color: string; width: number; label: string };

export interface RegionInfo {
    id: string;
    index: number;
    color: string;
    label: string;
}

export interface ImageAnnotatorHandle {
    /** Composite image + numbered region marks into a PNG data URL at natural resolution. */
    flatten: () => string | null;
    undo: () => void;
    redo: () => void;
    clear: () => void;
    setLabel: (id: string, label: string) => void;
    remove: (id: string) => void;
}

interface ImageAnnotatorProps {
    imageUrl: string;
    tool: AnnotationTool;
    color: string;
    /** Stroke width as a fraction of the image's smaller side (keeps strokes scale-stable). */
    strokeScale?: number;
    onChange?: (state: { canUndo: boolean; canRedo: boolean; regions: RegionInfo[] }) => void;
    className?: string;
}

const MAX_CANVAS_SIDE = 2200; // cap internal resolution for draw performance on huge images

const isLightColor = (hex: string) => {
    const c = hex.replace('#', '');
    if (c.length < 6) return false;
    const r = parseInt(c.slice(0, 2), 16);
    const g = parseInt(c.slice(2, 4), 16);
    const b = parseInt(c.slice(4, 6), 16);
    return 0.299 * r + 0.587 * g + 0.114 * b > 160;
};

const anchorOf = (r: Geometry): Point => {
    if (r.type === 'brush') return r.points[0] ?? { x: 0, y: 0 };
    if (r.type === 'arrow') return r.a;
    return { x: Math.min(r.a.x, r.b.x), y: Math.min(r.a.y, r.b.y) };
};

// Draw one region's geometry, then its numbered badge, onto a context sized to the canvas pixels.
function drawRegion(ctx: CanvasRenderingContext2D, region: Region, w: number, h: number, badgeR: number) {
    const px = (p: Point) => ({ x: p.x * w, y: p.y * h });
    ctx.strokeStyle = region.color;
    ctx.fillStyle = region.color;
    ctx.lineJoin = 'round';
    ctx.lineCap = 'round';
    ctx.lineWidth = region.width;

    if (region.type === 'brush') {
        if (region.points.length) {
            ctx.beginPath();
            region.points.forEach((p, i) => {
                const { x, y } = px(p);
                if (i === 0) ctx.moveTo(x, y);
                else ctx.lineTo(x, y);
            });
            ctx.stroke();
        }
    } else if (region.type === 'rect') {
        const a = px(region.a);
        const b = px(region.b);
        ctx.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
    } else if (region.type === 'ellipse') {
        const a = px(region.a);
        const b = px(region.b);
        ctx.beginPath();
        ctx.ellipse((a.x + b.x) / 2, (a.y + b.y) / 2, Math.abs(b.x - a.x) / 2, Math.abs(b.y - a.y) / 2, 0, 0, Math.PI * 2);
        ctx.stroke();
    } else if (region.type === 'arrow') {
        const a = px(region.a);
        const b = px(region.b);
        ctx.beginPath();
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
        ctx.stroke();
        const angle = Math.atan2(b.y - a.y, b.x - a.x);
        const head = Math.max(region.width * 3.5, 10);
        ctx.beginPath();
        ctx.moveTo(b.x, b.y);
        ctx.lineTo(b.x - head * Math.cos(angle - Math.PI / 6), b.y - head * Math.sin(angle - Math.PI / 6));
        ctx.lineTo(b.x - head * Math.cos(angle + Math.PI / 6), b.y - head * Math.sin(angle + Math.PI / 6));
        ctx.closePath();
        ctx.fill();
    }

    // Numbered badge at the region's anchor.
    const anchor = px(anchorOf(region));
    const cx = Math.max(badgeR, Math.min(w - badgeR, anchor.x));
    const cy = Math.max(badgeR, Math.min(h - badgeR, anchor.y));
    ctx.beginPath();
    ctx.arc(cx, cy, badgeR, 0, Math.PI * 2);
    ctx.fillStyle = region.color;
    ctx.fill();
    ctx.lineWidth = Math.max(2, badgeR * 0.12);
    ctx.strokeStyle = 'rgba(0,0,0,0.35)';
    ctx.stroke();
    ctx.fillStyle = isLightColor(region.color) ? '#111111' : '#ffffff';
    ctx.font = `700 ${Math.round(badgeR * 1.25)}px ui-sans-serif, system-ui, sans-serif`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(String(region.index), cx, cy + badgeR * 0.05);
    ctx.textAlign = 'start';
}

export const ImageAnnotator = forwardRef<ImageAnnotatorHandle, ImageAnnotatorProps>(function ImageAnnotator(
    { imageUrl, tool, color, strokeScale = 0.006, onChange, className },
    ref
) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const imgRef = useRef<HTMLImageElement | null>(null);
    const [natural, setNatural] = useState<{ w: number; h: number } | null>(null);
    const regionsRef = useRef<Region[]>([]);
    const redoRef = useRef<Region[]>([]);
    const draftRef = useRef<Geometry & { color: string; width: number } | null>(null);
    const drawingRef = useRef(false);
    const idRef = useRef(0);
    // Inline per-region description input shown right after a region is drawn.
    const [labelEditor, setLabelEditor] = useState<{ id: string; left: number; top: number } | null>(null);

    const emitChange = useCallback(() => {
        onChange?.({
            canUndo: regionsRef.current.length > 0,
            canRedo: redoRef.current.length > 0,
            regions: regionsRef.current.map(r => ({ id: r.id, index: r.index, color: r.color, label: r.label })),
        });
    }, [onChange]);

    const badgeRadius = natural ? Math.max(10, Math.round(Math.min(natural.w, natural.h) * 0.022)) : 14;

    const repaint = useCallback(() => {
        const canvas = canvasRef.current;
        const img = imgRef.current;
        if (!canvas || !img || !natural) return;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        ctx.clearRect(0, 0, canvas.width, canvas.height);
        ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
        for (const r of regionsRef.current) drawRegion(ctx, r, canvas.width, canvas.height, badgeRadius);
        // the in-progress draft has no number yet — draw just its geometry
        const d = draftRef.current;
        if (d) drawRegion(ctx, { ...d, id: '_draft', index: regionsRef.current.length + 1, label: '' }, canvas.width, canvas.height, badgeRadius);
    }, [natural, badgeRadius]);

    useEffect(() => {
        let cancelled = false;
        const img = new Image();
        img.crossOrigin = 'anonymous';
        img.onload = () => {
            if (cancelled) return;
            imgRef.current = img;
            const ratio = Math.min(1, MAX_CANVAS_SIDE / Math.max(img.naturalWidth, img.naturalHeight));
            setNatural({ w: Math.round(img.naturalWidth * ratio), h: Math.round(img.naturalHeight * ratio) });
            regionsRef.current = [];
            redoRef.current = [];
            draftRef.current = null;
            idRef.current = 0;
            setLabelEditor(null);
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

    const toNorm = useCallback((e: { clientX: number; clientY: number }): Point | null => {
        const canvas = canvasRef.current;
        if (!canvas) return null;
        const rect = canvas.getBoundingClientRect();
        const x = (e.clientX - rect.left) / rect.width;
        const y = (e.clientY - rect.top) / rect.height;
        return { x: Math.min(1, Math.max(0, x)), y: Math.min(1, Math.max(0, y)) };
    }, []);

    // Place the inline description input at a region's anchor (in container CSS coords).
    const openLabelEditor = useCallback((id: string, anchor: Point) => {
        const canvas = canvasRef.current;
        if (!canvas?.parentElement) return;
        const rect = canvas.getBoundingClientRect();
        const parent = canvas.parentElement.getBoundingClientRect();
        setLabelEditor({
            id,
            left: rect.left - parent.left + anchor.x * rect.width,
            top: rect.top - parent.top + anchor.y * rect.height + 14,
        });
    }, []);

    const handlePointerDown = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            if (labelEditor) return;
            const p = toNorm(e);
            if (!p) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            drawingRef.current = true;
            if (tool === 'brush') draftRef.current = { type: 'brush', color, width: strokeWidth, points: [p] };
            else draftRef.current = { type: tool, color, width: strokeWidth, a: p, b: p };
            repaint();
        },
        [tool, color, strokeWidth, toNorm, repaint, labelEditor]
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
            draftRef.current = null;
            const tiny = d.type !== 'brush' && Math.abs(d.a.x - d.b.x) < 0.01 && Math.abs(d.a.y - d.b.y) < 0.01;
            const emptyBrush = d.type === 'brush' && d.points.length < 2;
            if (tiny || emptyBrush) {
                repaint();
                return;
            }
            const id = `r${++idRef.current}`;
            const region: Region = { ...d, id, index: regionsRef.current.length + 1, label: '' } as Region;
            regionsRef.current = [...regionsRef.current, region];
            redoRef.current = [];
            repaint();
            emitChange();
            openLabelEditor(id, anchorOf(region));
            try {
                e.currentTarget.releasePointerCapture(e.pointerId);
            } catch {
                /* noop */
            }
        },
        [repaint, emitChange, openLabelEditor]
    );

    const setLabelInternal = useCallback(
        (id: string, label: string) => {
            const r = regionsRef.current.find(x => x.id === id);
            if (!r) return;
            r.label = label;
            emitChange();
        },
        [emitChange]
    );

    // Renumber regions after a removal so badges stay 1..N contiguous.
    const renumber = useCallback(() => {
        regionsRef.current.forEach((r, i) => {
            r.index = i + 1;
        });
    }, []);

    useImperativeHandle(
        ref,
        () => ({
            flatten: () => {
                const canvas = canvasRef.current;
                if (!canvas || !natural) return null;
                repaint();
                try {
                    return canvas.toDataURL('image/png');
                } catch {
                    return null;
                }
            },
            undo: () => {
                const last = regionsRef.current[regionsRef.current.length - 1];
                if (!last) return;
                regionsRef.current = regionsRef.current.slice(0, -1);
                redoRef.current = [...redoRef.current, last];
                setLabelEditor(prev => (prev?.id === last.id ? null : prev));
                renumber();
                repaint();
                emitChange();
            },
            redo: () => {
                const next = redoRef.current[redoRef.current.length - 1];
                if (!next) return;
                redoRef.current = redoRef.current.slice(0, -1);
                regionsRef.current = [...regionsRef.current, next];
                renumber();
                repaint();
                emitChange();
            },
            clear: () => {
                if (regionsRef.current.length === 0) return;
                redoRef.current = [...regionsRef.current.slice().reverse(), ...redoRef.current];
                regionsRef.current = [];
                draftRef.current = null;
                setLabelEditor(null);
                repaint();
                emitChange();
            },
            setLabel: setLabelInternal,
            remove: (id: string) => {
                if (!regionsRef.current.some(r => r.id === id)) return;
                regionsRef.current = regionsRef.current.filter(r => r.id !== id);
                setLabelEditor(prev => (prev?.id === id ? null : prev));
                renumber();
                repaint();
                emitChange();
            },
        }),
        [natural, repaint, emitChange, setLabelInternal, renumber]
    );

    const editingRegion = labelEditor ? regionsRef.current.find(r => r.id === labelEditor.id) : null;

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
                    cursor: 'crosshair',
                    display: natural ? 'block' : 'none',
                }}
            />
            {labelEditor && editingRegion && (
                <input
                    autoFocus
                    value={editingRegion.label}
                    onChange={e => setLabelInternal(labelEditor.id, e.target.value)}
                    onBlur={() => setLabelEditor(null)}
                    onKeyDown={e => {
                        if (e.key === 'Enter' || e.key === 'Escape') setLabelEditor(null);
                    }}
                    placeholder={`区域 ${editingRegion.index}：要怎么改？`}
                    style={{
                        position: 'absolute',
                        left: Math.max(4, Math.min(labelEditor.left, (canvasRef.current?.clientWidth ?? 400) - 220)),
                        top: labelEditor.top,
                        zIndex: 30,
                        background: 'rgba(0,0,0,0.82)',
                        color: '#fff',
                        border: `2px solid ${editingRegion.color}`,
                        borderRadius: 6,
                        padding: '4px 8px',
                        fontSize: 13,
                        outline: 'none',
                        width: 220,
                    }}
                />
            )}
        </div>
    );
});
