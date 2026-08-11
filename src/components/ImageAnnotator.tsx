import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import { X } from 'lucide-react';

// Drawing primitives. Coordinates are NORMALIZED to [0,1] against the image's natural size, so
// the same shapes render crisply at any display size and flatten losslessly onto the full image.
export type AnnotationTool = 'select' | 'brush' | 'rect' | 'ellipse' | 'arrow';

interface Point {
    x: number;
    y: number;
}

// Each shape is a numbered REGION carrying its own per-region instruction (`label`). The number
// badge is drawn on the image so the model can map "区域②" in the prompt to the marked spot; the
// label text itself lives in an elegant chip anchored to the region (HTML, not baked into the PNG).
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
}

interface ImageAnnotatorProps {
    imageUrl: string;
    tool: AnnotationTool;
    color: string;
    /** Stroke width as a fraction of the image's smaller side (keeps strokes scale-stable). */
    strokeScale?: number;
    onChange?: (state: { canUndo: boolean; canRedo: boolean; regions: RegionInfo[] }) => void;
    className?: string;
    /** Localized strings (kept as props so this component stays i18n-agnostic). */
    regionPlaceholder?: string;
    removeRegionLabel?: string;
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

const bboxOf = (r: Geometry) => {
    if (r.type === 'brush') {
        const xs = r.points.map(p => p.x);
        const ys = r.points.map(p => p.y);
        return { minX: Math.min(...xs), minY: Math.min(...ys), maxX: Math.max(...xs), maxY: Math.max(...ys) };
    }
    return { minX: Math.min(r.a.x, r.b.x), minY: Math.min(r.a.y, r.b.y), maxX: Math.max(r.a.x, r.b.x), maxY: Math.max(r.a.y, r.b.y) };
};

const badgeAnchorOf = (r: Geometry): Point => {
    if (r.type === 'brush') return r.points[0] ?? { x: 0, y: 0 };
    if (r.type === 'arrow') return r.a;
    return { x: Math.min(r.a.x, r.b.x), y: Math.min(r.a.y, r.b.y) };
};

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));

// The actual rendered image rect inside a canvas element that uses `object-fit: contain`. When the
// element's box aspect differs from the image's, the image is letterboxed (centered with margins),
// so pointer↔image mapping (and chip anchoring) must use THIS rect, not the raw element box —
// otherwise marks drift by the letterbox margin.
const fitContain = (boxW: number, boxH: number, aspect: number) => {
    if (boxW <= 0 || boxH <= 0 || !isFinite(aspect) || aspect <= 0) return { ox: 0, oy: 0, rw: boxW, rh: boxH };
    if (aspect > boxW / boxH) {
        const rh = boxW / aspect;
        return { ox: 0, oy: (boxH - rh) / 2, rw: boxW, rh };
    }
    const rw = boxH * aspect;
    return { ox: (boxW - rw) / 2, oy: 0, rw, rh: boxH };
};

// Hit-test by bbox (with padding so thin lines/arrows are still clickable); topmost wins.
const HIT_PAD = 0.015;
const hitTestRegions = (regions: Region[], p: Point): string | null => {
    for (let i = regions.length - 1; i >= 0; i--) {
        const b = bboxOf(regions[i]);
        if (p.x >= b.minX - HIT_PAD && p.x <= b.maxX + HIT_PAD && p.y >= b.minY - HIT_PAD && p.y <= b.maxY + HIT_PAD) {
            return regions[i].id;
        }
    }
    return null;
};

const cloneGeometry = (g: Geometry): Geometry =>
    g.type === 'brush' ? { type: 'brush', points: g.points.map(p => ({ ...p })) } : { type: g.type, a: { ...g.a }, b: { ...g.b } };

// Set a region's geometry to `orig` shifted by (dx,dy), clamped to the image bounds.
const applyTranslate = (r: Region, orig: Geometry, dx: number, dy: number) => {
    if (r.type === 'brush' && orig.type === 'brush') {
        r.points = orig.points.map(p => ({ x: clamp01(p.x + dx), y: clamp01(p.y + dy) }));
    } else if (r.type !== 'brush' && orig.type !== 'brush') {
        r.a = { x: clamp01(orig.a.x + dx), y: clamp01(orig.a.y + dy) };
        r.b = { x: clamp01(orig.b.x + dx), y: clamp01(orig.b.y + dy) };
    }
};

// Draw one region's geometry + its numbered badge onto a context sized to the canvas pixels.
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

    const anchor = px(badgeAnchorOf(region));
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
    { imageUrl, tool, color, strokeScale = 0.006, onChange, className, regionPlaceholder, removeRegionLabel },
    ref
) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const imgRef = useRef<HTMLImageElement | null>(null);
    const [natural, setNatural] = useState<{ w: number; h: number } | null>(null);
    const regionsRef = useRef<Region[]>([]);
    const redoRef = useRef<Region[]>([]);
    const draftRef = useRef<(Geometry & { color: string; width: number }) | null>(null);
    const drawingRef = useRef(false);
    const idRef = useRef(0);
    // State mirror that drives the HTML label chips (regionsRef stays the canvas source of truth).
    const [regionList, setRegionList] = useState<Region[]>([]);
    const [canvasBox, setCanvasBox] = useState({ w: 0, h: 0 });
    const [focusId, setFocusId] = useState<string | null>(null);
    const inputRefs = useRef<Map<string, HTMLInputElement>>(new Map());
    const [selectedId, setSelectedId] = useState<string | null>(null);
    const moveDragRef = useRef<{ id: string; start: Point; orig: Geometry } | null>(null);

    // Focus the newly-added region's input WITHOUT scrolling — autoFocus would scroll-into-view
    // and jolt the layout. Runs after the chip mounts (ref registered below).
    useEffect(() => {
        if (!focusId) return;
        inputRefs.current.get(focusId)?.focus({ preventScroll: true });
        setFocusId(null);
    }, [focusId, regionList]);

    const sync = useCallback(() => {
        setRegionList([...regionsRef.current]);
        onChange?.({
            canUndo: regionsRef.current.length > 0,
            canRedo: redoRef.current.length > 0,
            regions: regionsRef.current.map(r => ({ id: r.id, index: r.index, color: r.color, label: r.label })),
        });
    }, [onChange]);

    const badgeRadius = natural ? Math.max(10, Math.round(Math.min(natural.w, natural.h) * 0.022)) : 14;

    const repaint = useCallback(
        (forExport = false) => {
            const canvas = canvasRef.current;
            const img = imgRef.current;
            if (!canvas || !img || !natural) return;
            const ctx = canvas.getContext('2d');
            if (!ctx) return;
            ctx.clearRect(0, 0, canvas.width, canvas.height);
            ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
            for (const r of regionsRef.current) drawRegion(ctx, r, canvas.width, canvas.height, badgeRadius);
            const d = draftRef.current;
            if (d) drawRegion(ctx, { ...d, id: '_draft', index: regionsRef.current.length + 1, label: '' }, canvas.width, canvas.height, badgeRadius);
            // Selection highlight: dashed box around the selected region's bbox. Skipped for export
            // (forExport) so the on-screen-only highlight never bakes into the flattened PNG.
            if (!forExport && selectedId) {
                const sel = regionsRef.current.find(r => r.id === selectedId);
                if (sel) {
                    const b = bboxOf(sel);
                    const pad = Math.max(6, badgeRadius * 0.5);
                    ctx.save();
                    ctx.setLineDash([7, 4]);
                    ctx.lineWidth = Math.max(2, badgeRadius * 0.18);
                    ctx.strokeStyle = 'rgba(255,255,255,0.95)';
                    ctx.strokeRect(
                        b.minX * canvas.width - pad,
                        b.minY * canvas.height - pad,
                        (b.maxX - b.minX) * canvas.width + pad * 2,
                        (b.maxY - b.minY) * canvas.height + pad * 2
                    );
                    ctx.restore();
                }
            }
        },
        [natural, badgeRadius, selectedId]
    );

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
            setFocusId(null);
            setSelectedId(null);
            moveDragRef.current = null;
            sync();
        };
        img.src = imageUrl;
        return () => {
            cancelled = true;
        };
    }, [imageUrl, sync]);

    useEffect(() => {
        if (natural) repaint();
    }, [natural, repaint]);

    // Track the canvas's displayed CSS size so label chips stay anchored on resize.
    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const update = () => setCanvasBox({ w: canvas.clientWidth, h: canvas.clientHeight });
        update();
        const ro = new ResizeObserver(update);
        ro.observe(canvas);
        return () => ro.disconnect();
    }, [natural]);

    const strokeWidth = natural ? Math.max(2, Math.round(Math.min(natural.w, natural.h) * strokeScale)) : 3;

    const toNorm = useCallback(
        (e: { clientX: number; clientY: number }): Point | null => {
            const canvas = canvasRef.current;
            if (!canvas || !natural) return null;
            const rect = canvas.getBoundingClientRect();
            // Map within the actual rendered image rect (object-fit: contain), not the element box.
            const { ox, oy, rw, rh } = fitContain(rect.width, rect.height, natural.w / natural.h);
            return { x: clamp01((e.clientX - rect.left - ox) / rw), y: clamp01((e.clientY - rect.top - oy) / rh) };
        },
        [natural]
    );

    const handlePointerDown = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            const p = toNorm(e);
            if (!p) return;
            // Select / move mode: click a region to select it; drag to move it.
            if (tool === 'select') {
                const hitId = hitTestRegions(regionsRef.current, p);
                setSelectedId(hitId);
                if (hitId) {
                    const r = regionsRef.current.find(x => x.id === hitId);
                    if (r) {
                        moveDragRef.current = { id: hitId, start: p, orig: cloneGeometry(r) };
                        e.currentTarget.setPointerCapture(e.pointerId);
                    }
                }
                return;
            }
            e.currentTarget.setPointerCapture(e.pointerId);
            drawingRef.current = true;
            if (tool === 'brush') draftRef.current = { type: 'brush', color, width: strokeWidth, points: [p] };
            else draftRef.current = { type: tool, color, width: strokeWidth, a: p, b: p };
            repaint();
        },
        [tool, color, strokeWidth, toNorm, repaint]
    );

    const handlePointerMove = useCallback(
        (e: React.PointerEvent<HTMLCanvasElement>) => {
            // Moving a selected region.
            if (moveDragRef.current) {
                const p = toNorm(e);
                if (!p) return;
                const { id, start, orig } = moveDragRef.current;
                const r = regionsRef.current.find(x => x.id === id);
                if (r) {
                    applyTranslate(r, orig, p.x - start.x, p.y - start.y);
                    repaint();
                    setRegionList([...regionsRef.current]); // keep the chip anchored live
                }
                return;
            }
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
            // Finish moving a selected region.
            if (moveDragRef.current) {
                moveDragRef.current = null;
                sync();
                try {
                    e.currentTarget.releasePointerCapture(e.pointerId);
                } catch {
                    /* noop */
                }
                return;
            }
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
            const region = { ...d, id, index: regionsRef.current.length + 1, label: '' } as Region;
            regionsRef.current = [...regionsRef.current, region];
            redoRef.current = [];
            setFocusId(id);
            repaint();
            sync();
            try {
                e.currentTarget.releasePointerCapture(e.pointerId);
            } catch {
                /* noop */
            }
        },
        [repaint, sync]
    );

    const setLabel = useCallback(
        (id: string, label: string) => {
            const r = regionsRef.current.find(x => x.id === id);
            if (!r) return;
            r.label = label;
            sync();
        },
        [sync]
    );

    const renumber = useCallback(() => {
        regionsRef.current.forEach((r, i) => {
            r.index = i + 1;
        });
    }, []);

    const removeRegion = useCallback(
        (id: string) => {
            if (!regionsRef.current.some(r => r.id === id)) return;
            regionsRef.current = regionsRef.current.filter(r => r.id !== id);
            setSelectedId(prev => (prev === id ? null : prev));
            renumber();
            repaint();
            sync();
        },
        [renumber, repaint, sync]
    );

    // Delete the selected region with Delete/Backspace — ignored while typing in a chip input.
    useEffect(() => {
        if (!selectedId) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key !== 'Delete' && e.key !== 'Backspace') return;
            const ae = document.activeElement as HTMLElement | null;
            if (ae && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA' || ae.isContentEditable)) return;
            e.preventDefault();
            removeRegion(selectedId);
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [selectedId, removeRegion]);

    // Switching to a drawing tool clears the current selection (and its highlight).
    useEffect(() => {
        if (tool !== 'select') setSelectedId(null);
    }, [tool]);

    // Deselect (hide the highlight) when the user interacts anywhere outside the canvas — clicking
    // the toolbar, a label chip, the instruction box, etc. Clicks on the canvas are handled by the
    // select tool itself. Keeps the highlight contextual: only shown while focusing that region.
    useEffect(() => {
        if (!selectedId) return;
        const onDocPointerDown = (e: PointerEvent) => {
            const canvas = canvasRef.current;
            if (canvas && e.target instanceof Node && canvas.contains(e.target)) return;
            setSelectedId(null);
        };
        document.addEventListener('pointerdown', onDocPointerDown);
        return () => document.removeEventListener('pointerdown', onDocPointerDown);
    }, [selectedId]);

    useImperativeHandle(
        ref,
        () => ({
            flatten: () => {
                const canvas = canvasRef.current;
                if (!canvas || !natural) return null;
                repaint(true); // export pass: image + marks + badges, but NOT the selection highlight
                let url: string | null = null;
                try {
                    url = canvas.toDataURL('image/png');
                } catch {
                    url = null;
                }
                repaint(); // restore the on-screen view (with any selection highlight)
                return url;
            },
            undo: () => {
                const last = regionsRef.current[regionsRef.current.length - 1];
                if (!last) return;
                regionsRef.current = regionsRef.current.slice(0, -1);
                redoRef.current = [...redoRef.current, last];
                renumber();
                repaint();
                sync();
            },
            redo: () => {
                const next = redoRef.current[redoRef.current.length - 1];
                if (!next) return;
                redoRef.current = redoRef.current.slice(0, -1);
                regionsRef.current = [...regionsRef.current, next];
                renumber();
                repaint();
                sync();
            },
            clear: () => {
                if (regionsRef.current.length === 0) return;
                redoRef.current = [...regionsRef.current.slice().reverse(), ...redoRef.current];
                regionsRef.current = [];
                draftRef.current = null;
                setSelectedId(null);
                repaint();
                sync();
            },
        }),
        [natural, repaint, sync, renumber]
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
                    cursor: tool === 'select' ? 'default' : 'crosshair',
                    display: natural ? 'block' : 'none',
                }}
            />

            {/* Elegant label chip anchored to each region — describe a spot right where it sits.
                Positioned within the rendered image rect (object-fit: contain), matching toNorm. */}
            {(() => {
                const fit = fitContain(canvasBox.w, canvasBox.h, natural ? natural.w / natural.h : 1);
                return regionList.map(r => {
                    const box = bboxOf(r);
                    const below = box.maxY < 0.84;
                    const left = fit.ox + box.minX * fit.rw;
                    const top = fit.oy + (below ? box.maxY : box.minY) * fit.rh;
                    const light = isLightColor(r.color);
                    return (
                        <div
                            key={r.id}
                            className="group/chip"
                            style={{
                                position: 'absolute',
                                left: Math.max(0, Math.min(left, Math.max(0, canvasBox.w - 60))),
                                top,
                                transform: below ? 'translateY(8px)' : 'translateY(calc(-100% - 8px))',
                                zIndex: 20,
                                maxWidth: Math.max(140, canvasBox.w * 0.6),
                            }}
                        >
                            <div
                                className="flex items-center gap-1.5 rounded-full py-1 pl-1 pr-1.5 shadow-lg backdrop-blur-md"
                                style={{ background: 'rgba(10,10,12,0.72)', border: `1px solid ${r.color}` }}
                            >
                                <span
                                    className="flex items-center justify-center w-5 h-5 shrink-0 rounded-full text-[11px] font-bold"
                                    style={{ background: r.color, color: light ? '#111' : '#fff' }}
                                >
                                    {r.index}
                                </span>
                                <input
                                    value={r.label}
                                    ref={el => {
                                        if (el) inputRefs.current.set(r.id, el);
                                        else inputRefs.current.delete(r.id);
                                    }}
                                    onChange={e => setLabel(r.id, e.target.value)}
                                    onPointerDown={e => e.stopPropagation()}
                                    onKeyDown={e => {
                                        if (e.key === 'Enter' || e.key === 'Escape') (e.target as HTMLInputElement).blur();
                                    }}
                                    placeholder={regionPlaceholder}
                                    className="w-44 max-w-[40vw] bg-transparent text-white placeholder:text-white/40 text-[13px] outline-none"
                                />
                                <button
                                    onPointerDown={e => e.stopPropagation()}
                                    onClick={() => removeRegion(r.id)}
                                    title={removeRegionLabel}
                                    className="flex items-center justify-center w-5 h-5 shrink-0 rounded-full text-white/45 hover:text-white hover:bg-white/15 opacity-0 transition-opacity group-hover/chip:opacity-100"
                                >
                                    <X className="w-3 h-3" />
                                </button>
                            </div>
                        </div>
                    );
                });
            })()}
        </div>
    );
});
