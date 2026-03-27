import { memo, useRef, useEffect, useCallback, useState } from 'react';
import { createPortal } from 'react-dom';
import { useScrollDebugState, clearScrollLog, type ScrollDebugEntry } from '@/lib/scrollDebugLog';

const triggerColors: Record<string, string> = {
    'auto-content': '#4ade80', // green — normal auto-scroll on content change
    'auto-resume': '#60a5fa', // blue — user scrolled back to bottom
    'raf-follow': '#a78bfa', // purple — RAF loop following scrollSize growth
    initial: '#facc15', // yellow — initial thread load scroll
    'user-scroll': '#e5e5e5', // white — user scrolling
    'scroll-end': '#6b7280', // gray — scroll momentum ended
    imperative: '#f472b6', // pink — external scrollToBottom call
    'state-change': '#fb923c', // orange — isAtBottom state change
};

/** Visual bar showing scroll position within the total scroll range */
const ScrollPositionBar = memo(({ offset, size, viewport }: { offset: number; size: number; viewport: number }) => {
    if (size <= 0) return null;
    const thumbRatio = Math.min(viewport / size, 1);
    const thumbTop = size > viewport ? (offset / (size - viewport)) * (1 - thumbRatio) : 0;

    return (
        <div
            style={{
                position: 'relative',
                height: 8,
                background: 'rgba(255,255,255,0.1)',
                borderRadius: 4,
                overflow: 'hidden',
                marginBottom: 6,
            }}
        >
            <div
                style={{
                    position: 'absolute',
                    left: `${thumbTop * 100}%`,
                    width: `${thumbRatio * 100}%`,
                    height: '100%',
                    background: '#4ade80',
                    borderRadius: 4,
                    minWidth: 4,
                }}
            />
        </div>
    );
});
ScrollPositionBar.displayName = 'ScrollPositionBar';

/** Single log entry row */
const LogEntry = memo(({ entry, baseTime }: { entry: ScrollDebugEntry; baseTime: number }) => {
    const elapsed = ((entry.t - baseTime) / 1000).toFixed(2);
    const color = triggerColors[entry.trigger] || '#e5e5e5';
    return (
        <div style={{ display: 'flex', gap: 6, lineHeight: 1.6, whiteSpace: 'nowrap' }}>
            <span style={{ color: '#6b7280', minWidth: 52, textAlign: 'right' }}>{elapsed}s</span>
            <span
                style={{
                    color: '#000',
                    backgroundColor: color,
                    borderRadius: 3,
                    padding: '0 4px',
                    fontWeight: 600,
                    minWidth: 90,
                    textAlign: 'center',
                    fontSize: 10,
                }}
            >
                {entry.trigger}
            </span>
            <span style={{ color: '#e5e5e5', flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>{entry.action}</span>
            <span style={{ color: '#6b7280', minWidth: 60, textAlign: 'right' }}>↕{Math.round(entry.bottom)}px</span>
        </div>
    );
});
LogEntry.displayName = 'LogEntry';

/** Hook for draggable positioning */
function useDraggable(initialPos: { x: number; y: number }) {
    const [pos, setPos] = useState(initialPos);
    const dragging = useRef(false);
    const dragStart = useRef({ x: 0, y: 0 });
    const posRef = useRef(pos);
    posRef.current = pos;

    const onMouseDown = useCallback((e: React.MouseEvent) => {
        // Only start drag on the header area (check for data attribute)
        if (!(e.target as HTMLElement).closest('[data-drag-handle]')) return;
        dragging.current = true;
        dragStart.current = { x: e.clientX - posRef.current.x, y: e.clientY - posRef.current.y };
        e.preventDefault();
    }, []);

    useEffect(() => {
        const onMouseMove = (e: MouseEvent) => {
            if (!dragging.current) return;
            setPos({
                x: e.clientX - dragStart.current.x,
                y: e.clientY - dragStart.current.y,
            });
        };
        const onMouseUp = () => {
            dragging.current = false;
        };
        window.addEventListener('mousemove', onMouseMove);
        window.addEventListener('mouseup', onMouseUp);
        return () => {
            window.removeEventListener('mousemove', onMouseMove);
            window.removeEventListener('mouseup', onMouseUp);
        };
    }, []);

    return { pos, onMouseDown };
}

export const ScrollDebugOverlay = memo(() => {
    const state = useScrollDebugState();
    const logContainerRef = useRef<HTMLDivElement>(null);

    // Default position: bottom-right, offset so it doesn't overlap buttons
    const { pos, onMouseDown } = useDraggable({
        x: typeof window !== 'undefined' ? window.innerWidth - 572 : 200,
        y: typeof window !== 'undefined' ? window.innerHeight - 450 : 200,
    });

    // Auto-scroll log to bottom
    useEffect(() => {
        const container = logContainerRef.current;
        if (container) {
            container.scrollTop = container.scrollHeight;
        }
    }, [state.log.length]);

    const baseTime = state.log.length > 0 ? state.log[0].t : 0;
    const distBottom = Math.round(state.distanceFromBottom);

    return createPortal(
        <div
            onMouseDown={onMouseDown}
            style={{
                position: 'fixed',
                left: pos.x,
                top: pos.y,
                width: 560,
                zIndex: 99999,
                background: 'rgba(0,0,0,0.92)',
                color: '#e5e5e5',
                fontFamily: 'ui-monospace, "SF Mono", Monaco, monospace',
                fontSize: 11,
                lineHeight: 1.5,
                borderRadius: 8,
                padding: '8px 12px',
                pointerEvents: 'auto',
                maxHeight: 400,
                display: 'flex',
                flexDirection: 'column',
                boxShadow: '0 4px 24px rgba(0,0,0,0.5)',
            }}
        >
            {/* Header — drag handle */}
            <div
                data-drag-handle
                style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    marginBottom: 6,
                    cursor: 'grab',
                    userSelect: 'none',
                }}
            >
                <span data-drag-handle style={{ fontWeight: 700, fontSize: 12 }}>
                    ⠿ Scroll Debug
                </span>
                <button
                    onClick={clearScrollLog}
                    style={{
                        background: 'rgba(255,255,255,0.1)',
                        border: 'none',
                        color: '#e5e5e5',
                        borderRadius: 4,
                        padding: '1px 8px',
                        cursor: 'pointer',
                        fontSize: 10,
                    }}
                >
                    Clear
                </button>
            </div>

            {/* Stats bar */}
            <div style={{ display: 'flex', gap: 14, marginBottom: 6, flexWrap: 'wrap' }}>
                <span>
                    atBottom: <b style={{ color: state.isAtBottom ? '#4ade80' : '#ef4444' }}>{state.isAtBottom ? 'YES' : 'NO'}</b>
                </span>
                <span>
                    scrolling: <b style={{ color: state.isScrolling ? '#facc15' : '#6b7280' }}>{state.isScrolling ? 'YES' : 'no'}</b>
                </span>
                <span>
                    generating: <b style={{ color: state.isGenerating ? '#60a5fa' : '#6b7280' }}>{state.isGenerating ? 'YES' : 'no'}</b>
                </span>
                <span>
                    ↕bottom: <b style={{ color: distBottom <= 100 ? '#4ade80' : distBottom <= 300 ? '#facc15' : '#ef4444' }}>{distBottom}px</b>
                </span>
            </div>

            {/* Scroll metrics */}
            <div style={{ display: 'flex', gap: 14, marginBottom: 4, color: '#888', fontSize: 10 }}>
                <span>offset: {Math.round(state.scrollOffset)}</span>
                <span>size: {Math.round(state.scrollSize)}</span>
                <span>viewport: {Math.round(state.viewportSize)}</span>
            </div>

            {/* Position bar */}
            <ScrollPositionBar offset={state.scrollOffset} size={state.scrollSize} viewport={state.viewportSize} />

            {/* Legend */}
            <div style={{ display: 'flex', gap: 8, marginBottom: 4, fontSize: 10, flexWrap: 'wrap' }}>
                {Object.entries(triggerColors).map(([key, color]) => (
                    <span key={key} style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
                        <span style={{ display: 'inline-block', width: 8, height: 8, borderRadius: 2, backgroundColor: color }} />
                        <span style={{ color: '#888' }}>{key}</span>
                    </span>
                ))}
            </div>

            {/* Event log */}
            <div
                ref={logContainerRef}
                style={{
                    flex: 1,
                    overflow: 'auto',
                    minHeight: 0,
                    maxHeight: 200,
                    borderTop: '1px solid rgba(255,255,255,0.1)',
                    paddingTop: 4,
                }}
            >
                {state.log.length === 0 ? (
                    <div style={{ color: '#6b7280', textAlign: 'center', padding: '8px 0' }}>No scroll events yet</div>
                ) : (
                    state.log.map((entry, i) => <LogEntry key={i} entry={entry} baseTime={baseTime} />)
                )}
            </div>
        </div>,
        document.body
    );
});
ScrollDebugOverlay.displayName = 'ScrollDebugOverlay';
