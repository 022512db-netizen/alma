import { useState, useRef, useEffect, useCallback } from 'react';

interface UseZoomPanOptions {
    minScale?: number;
    maxScale?: number;
    step?: number;
    /**
     * Require Ctrl/Cmd for wheel zoom. True (default) for the inline-in-chat case so a
     * plain scroll still scrolls the page. Set false where the viewport owns its space
     * (the artifact panel) so a bare wheel zooms.
     */
    requireModifierForWheel?: boolean;
}

/**
 * Reusable pan + zoom interaction for a viewport element. Shared by the Mermaid
 * artifact panel and the inline chat diagram so both behave identically.
 *
 * - Wheel zoom optionally gated behind Ctrl/Cmd (see requireModifierForWheel). The
 *   wheel/touch listeners are attached natively with `{ passive: false }` so
 *   `preventDefault()` actually suppresses the browser's own zoom/scroll.
 * - Mouse drag pans; move/up are bound on `window` so a drag keeps working even when
 *   the cursor leaves the small inline viewport.
 * - Elements marked `[data-zoompan-ignore]` (e.g. the zoom controls) don't start a drag.
 */
export function useZoomPan({ minScale = 0.25, maxScale = 4, step = 0.25, requireModifierForWheel = true }: UseZoomPanOptions = {}) {
    // Callback ref + state (not a plain useRef) so the listener-binding effect re-runs
    // when the viewport element actually mounts. Consumers may render the container only
    // after an async gate — e.g. MermaidRenderer shows a loading spinner first — so on the
    // initial mount effect a useRef would still be null and the listeners would never bind.
    const [container, setContainer] = useState<HTMLDivElement | null>(null);
    const containerRef = useCallback((node: HTMLDivElement | null) => setContainer(node), []);
    const [scale, setScale] = useState(1);
    const [position, setPosition] = useState({ x: 0, y: 0 });
    const [isDragging, setIsDragging] = useState(false);

    // Latest position mirrored in a ref so the native drag handlers (bound once) read
    // the current offset without re-binding on every move.
    const positionRef = useRef(position);
    positionRef.current = position;

    const clamp = useCallback((s: number) => Math.max(minScale, Math.min(maxScale, s)), [minScale, maxScale]);

    const zoomIn = useCallback(() => setScale(s => clamp(s + step)), [clamp, step]);
    const zoomOut = useCallback(() => setScale(s => clamp(s - step)), [clamp, step]);
    const reset = useCallback(() => {
        setScale(1);
        setPosition({ x: 0, y: 0 });
    }, []);

    useEffect(() => {
        const el = container;
        if (!el) return;

        // --- Wheel zoom (bare wheel, or Ctrl/Cmd only — see requireModifierForWheel) ---
        const onWheel = (e: WheelEvent) => {
            if (requireModifierForWheel && !(e.ctrlKey || e.metaKey)) return; // plain scroll → let the page scroll
            e.preventDefault();
            const delta = e.deltaY > 0 ? -step : step;
            setScale(s => clamp(s + delta));
        };

        // --- Mouse drag to pan (move/up on window so it survives leaving the box) ---
        let dragStart: { x: number; y: number; posX: number; posY: number } | null = null;
        const onMouseMove = (e: MouseEvent) => {
            if (!dragStart) return;
            setPosition({ x: dragStart.posX + (e.clientX - dragStart.x), y: dragStart.posY + (e.clientY - dragStart.y) });
        };
        const onMouseUp = () => {
            dragStart = null;
            setIsDragging(false);
            window.removeEventListener('mousemove', onMouseMove);
            window.removeEventListener('mouseup', onMouseUp);
        };
        const onMouseDown = (e: MouseEvent) => {
            if (e.button !== 0) return;
            if ((e.target as HTMLElement).closest('[data-zoompan-ignore]')) return;
            e.preventDefault();
            dragStart = { x: e.clientX, y: e.clientY, posX: positionRef.current.x, posY: positionRef.current.y };
            setIsDragging(true);
            window.addEventListener('mousemove', onMouseMove);
            window.addEventListener('mouseup', onMouseUp);
        };

        // --- Touch: two-finger pinch zoom + one-finger drag ---
        let lastTouchDist: number | null = null;
        let touchDrag: { x: number; y: number; posX: number; posY: number } | null = null;
        const touchDist = (t: TouchList) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
        const onTouchStart = (e: TouchEvent) => {
            if (e.touches.length === 2) {
                e.preventDefault();
                lastTouchDist = touchDist(e.touches);
            } else if (e.touches.length === 1) {
                if ((e.target as HTMLElement).closest('[data-zoompan-ignore]')) return;
                touchDrag = { x: e.touches[0].clientX, y: e.touches[0].clientY, posX: positionRef.current.x, posY: positionRef.current.y };
                setIsDragging(true);
            }
        };
        const onTouchMove = (e: TouchEvent) => {
            if (e.touches.length === 2 && lastTouchDist != null) {
                e.preventDefault();
                const d = touchDist(e.touches);
                setScale(s => clamp(s * (d / lastTouchDist!)));
                lastTouchDist = d;
            } else if (e.touches.length === 1 && touchDrag) {
                setPosition({ x: touchDrag.posX + (e.touches[0].clientX - touchDrag.x), y: touchDrag.posY + (e.touches[0].clientY - touchDrag.y) });
            }
        };
        const onTouchEnd = () => {
            lastTouchDist = null;
            touchDrag = null;
            setIsDragging(false);
        };

        el.addEventListener('wheel', onWheel, { passive: false });
        el.addEventListener('mousedown', onMouseDown);
        el.addEventListener('touchstart', onTouchStart, { passive: false });
        el.addEventListener('touchmove', onTouchMove, { passive: false });
        el.addEventListener('touchend', onTouchEnd);

        return () => {
            el.removeEventListener('wheel', onWheel);
            el.removeEventListener('mousedown', onMouseDown);
            el.removeEventListener('touchstart', onTouchStart);
            el.removeEventListener('touchmove', onTouchMove);
            el.removeEventListener('touchend', onTouchEnd);
            window.removeEventListener('mousemove', onMouseMove);
            window.removeEventListener('mouseup', onMouseUp);
        };
    }, [container, clamp, step, requireModifierForWheel]);

    const transform = `translate(${position.x}px, ${position.y}px) scale(${scale})`;
    const isReset = scale === 1 && position.x === 0 && position.y === 0;

    return { containerRef, scale, position, isDragging, isReset, transform, zoomIn, zoomOut, reset };
}
