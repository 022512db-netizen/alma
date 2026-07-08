import { memo, useRef, useEffect, useCallback, useState } from 'react';
import { createPortal } from 'react-dom';
import { useDebugPanelState, setDebugPanelTab, type DebugTab } from '@/hooks/useDebugPanelState';
import { useScrollDebugState, clearScrollLog, type ScrollDebugEntry } from '@/lib/scrollDebugLog';
import { useStreamDebugInfo } from '@/lib/streamDebugStore';
import { useSSEDebugState, connectSSEDebug, disconnectSSEDebug, clearSSELog } from '@/lib/sseDebugStore';
import type { StreamDebugInfo } from '@/hooks/useSmoothStreamContent';

// ─── Shared ────────────────────────────────────────────────────────

const STORAGE_KEY = 'debug-panel-geometry';
const MIN_WIDTH = 360;
const MAX_WIDTH = 900;
const DEFAULT_WIDTH = 560;

interface PanelGeometry {
    x: number;
    y: number;
    width: number;
}

function loadGeometry(): PanelGeometry {
    try {
        const raw = localStorage.getItem(STORAGE_KEY);
        if (raw) {
            const parsed = JSON.parse(raw);
            if (typeof parsed.x === 'number' && typeof parsed.y === 'number' && typeof parsed.width === 'number') {
                return {
                    x: parsed.x,
                    y: parsed.y,
                    width: Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, parsed.width)),
                };
            }
        }
    } catch {
        // ignore
    }
    return {
        x: typeof window !== 'undefined' ? window.innerWidth - DEFAULT_WIDTH - 12 : 200,
        y: typeof window !== 'undefined' ? window.innerHeight - 500 : 200,
        width: DEFAULT_WIDTH,
    };
}

function saveGeometry(geo: PanelGeometry) {
    try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(geo));
    } catch {
        // ignore
    }
}

/** Hook for draggable + resizable panel geometry, persisted to localStorage */
function usePanelGeometry() {
    const [geo, setGeo] = useState<PanelGeometry>(loadGeometry);
    const geoRef = useRef(geo);
    geoRef.current = geo;

    // Interaction mode: 'drag' for moving, 'resize-left'/'resize-right' for width
    const mode = useRef<'idle' | 'drag' | 'resize-left' | 'resize-right'>('idle');
    const startMouse = useRef({ x: 0, y: 0 });
    const startGeo = useRef<PanelGeometry>(geo);

    const onDragStart = useCallback((e: React.MouseEvent) => {
        if (!(e.target as HTMLElement).closest('[data-drag-handle]')) return;
        mode.current = 'drag';
        startMouse.current = { x: e.clientX, y: e.clientY };
        startGeo.current = { ...geoRef.current };
        e.preventDefault();
    }, []);

    const onResizeStart = useCallback((edge: 'resize-left' | 'resize-right', e: React.MouseEvent) => {
        mode.current = edge;
        startMouse.current = { x: e.clientX, y: e.clientY };
        startGeo.current = { ...geoRef.current };
        e.preventDefault();
        e.stopPropagation();
    }, []);

    useEffect(() => {
        const onMouseMove = (e: MouseEvent) => {
            if (mode.current === 'idle') return;
            const dx = e.clientX - startMouse.current.x;
            const dy = e.clientY - startMouse.current.y;

            if (mode.current === 'drag') {
                setGeo({
                    ...geoRef.current,
                    x: startGeo.current.x + dx,
                    y: startGeo.current.y + dy,
                });
            } else if (mode.current === 'resize-right') {
                const newWidth = Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, startGeo.current.width + dx));
                setGeo({ ...geoRef.current, width: newWidth });
            } else if (mode.current === 'resize-left') {
                const newWidth = Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, startGeo.current.width - dx));
                const newX = startGeo.current.x + (startGeo.current.width - newWidth);
                setGeo({ ...geoRef.current, x: newX, width: newWidth });
            }
        };
        const onMouseUp = () => {
            if (mode.current !== 'idle') {
                mode.current = 'idle';
                saveGeometry(geoRef.current);
            }
        };
        window.addEventListener('mousemove', onMouseMove);
        window.addEventListener('mouseup', onMouseUp);
        return () => {
            window.removeEventListener('mousemove', onMouseMove);
            window.removeEventListener('mouseup', onMouseUp);
        };
    }, []);

    return { geo, onDragStart, onResizeStart };
}

const tabs: { key: DebugTab; label: string }[] = [
    { key: 'stream', label: 'Stream' },
    { key: 'scroll', label: 'Scroll' },
    { key: 'sse', label: 'SSE' },
];

// ─── Stream Debug Tab ──────────────────────────────────────────────

const CombinedChart = memo(({ series, height = 60, width }: { series: { data: number[]; color: string; label: string }[]; height?: number; width: number }) => {
    const maxLen = Math.max(...series.map(s => s.data.length));
    if (maxLen < 2) return null;
    const globalMax = Math.max(...series.flatMap(s => s.data), 1);

    return (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            <svg width={width} height={height} style={{ background: 'rgba(255,255,255,0.05)', borderRadius: 4 }}>
                {[0.25, 0.5, 0.75].map(r => (
                    <line key={r} x1={0} y1={height * r} x2={width} y2={height * r} stroke="rgba(255,255,255,0.06)" strokeDasharray="2,3" />
                ))}
                <text x={2} y={10} fill="#555" fontSize={8}>
                    {globalMax}
                </text>
                {series.map(({ data, color, label }) => {
                    if (data.length < 2) return null;
                    const points = data.map((v, i) => `${(i / (maxLen - 1)) * width},${height - (v / globalMax) * (height - 2) - 1}`).join(' ');
                    return <polyline key={label} points={points} fill="none" stroke={color} strokeWidth="1.5" opacity={0.9} />;
                })}
            </svg>
            <div style={{ display: 'flex', gap: 10, fontSize: 9 }}>
                {series.map(({ data, color, label }) => (
                    <span key={label} style={{ color }}>
                        ● {label}: <b>{data.length > 0 ? data[data.length - 1] : 0}</b>
                    </span>
                ))}
            </div>
        </div>
    );
});
CombinedChart.displayName = 'CombinedChart';

const phaseColors: Record<string, string> = {
    rendering: '#4ade80',
    waiting: '#facc15',
    flushing: '#60a5fa',
    idle: '#6b7280',
};

const StreamDebugTab = memo(({ debug, chartWidth }: { debug: StreamDebugInfo; chartWidth: number }) => {
    const {
        targetText,
        displayedPoint,
        totalChars,
        bufferChars,
        currentCps,
        arrivalCps,
        streaming,
        phase,
        renderStalls,
        apiStalls,
        cpsHistory,
        tpsHistory,
        bufferHistory,
    } = debug;

    const windowSize = 150;
    const windowStart = Math.max(0, displayedPoint - 30);
    const windowEnd = Math.min(totalChars, windowStart + windowSize);
    const targetChars = [...targetText];
    const windowChars = targetChars.slice(windowStart, windowEnd);

    return (
        <>
            {/* Stats bar */}
            <div style={{ display: 'flex', gap: 14, marginBottom: 6, flexWrap: 'wrap' }}>
                <span>
                    Phase: <b style={{ color: phaseColors[phase] || '#fff' }}>{phase}</b>
                </span>
                <span>
                    CPS: <b>{currentCps}</b> (arrival: {arrivalCps})
                </span>
                <span>
                    Displayed: <b>{displayedPoint}</b> / Total: <b>{totalChars}</b>
                </span>
                <span>
                    Buffer: <b style={{ color: bufferChars > 20 ? '#4ade80' : '#facc15' }}>{bufferChars}</b>
                </span>
                <span>{streaming ? '🔴 Streaming' : '⚪ Ended'}</span>
                <span>
                    Render stalls: <b style={{ color: renderStalls === 0 ? '#4ade80' : renderStalls <= 2 ? '#facc15' : '#ef4444' }}>{renderStalls}</b>
                </span>
                <span style={{ color: '#888' }}>API stalls: {apiStalls}</span>
            </div>
            {/* Combined chart */}
            <CombinedChart
                width={chartWidth}
                series={[
                    { data: tpsHistory, color: '#60a5fa', label: 'API TPS' },
                    { data: cpsHistory, color: '#4ade80', label: 'Render CPS' },
                    { data: bufferHistory, color: '#facc15', label: 'Buffer' },
                ]}
            />
            {/* Text window */}
            <div
                style={{
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-all',
                    lineHeight: 1.6,
                    maxHeight: 110,
                    overflow: 'hidden',
                }}
            >
                {windowStart > 0 && <span style={{ color: '#555' }}>…</span>}
                {windowChars.map((char, i) => {
                    const globalIdx = windowStart + i;
                    let bg = 'transparent';
                    let color: string;
                    if (globalIdx < displayedPoint) {
                        color = '#6b7280';
                    } else {
                        color = '#facc15';
                        bg = 'rgba(250,204,21,0.1)';
                    }
                    if (globalIdx === displayedPoint) {
                        bg = '#4ade80';
                        color = '#000';
                    }
                    return (
                        <span key={i} style={{ color, backgroundColor: bg }}>
                            {char === '\n' ? '↵\n' : char}
                        </span>
                    );
                })}
                {windowEnd < totalChars && <span style={{ color: '#555' }}>…</span>}
            </div>
            <div style={{ display: 'flex', gap: 12, marginTop: 4, fontSize: 10, color: '#888' }}>
                <span>
                    <span style={{ backgroundColor: '#4ade80', color: '#000', padding: '0 3px', borderRadius: 2 }}>█</span> cursor
                </span>
                <span style={{ color: '#facc15' }}>■ buffered</span>
                <span style={{ color: '#6b7280' }}>■ displayed</span>
            </div>
        </>
    );
});
StreamDebugTab.displayName = 'StreamDebugTab';

// ─── Scroll Debug Tab ──────────────────────────────────────────────

const triggerColors: Record<string, string> = {
    'auto-content': '#4ade80',
    'auto-resume': '#60a5fa',
    'raf-follow': '#a78bfa',
    initial: '#facc15',
    'user-scroll': '#e5e5e5',
    'scroll-end': '#6b7280',
    imperative: '#f472b6',
    'state-change': '#fb923c',
};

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

const ScrollDebugTab = memo(() => {
    const state = useScrollDebugState();
    const logContainerRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const container = logContainerRef.current;
        if (container) {
            container.scrollTop = container.scrollHeight;
        }
    }, [state.log.length]);

    const baseTime = state.log.length > 0 ? state.log[0].t : 0;
    const distBottom = Math.round(state.distanceFromBottom);

    return (
        <>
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
        </>
    );
});
ScrollDebugTab.displayName = 'ScrollDebugTab';

// ─── SSE Debug Tab ────────────────────────────────────────────────

const eventTypeColors: Record<string, string> = {
    'response.output_item.added': '#4ade80',
    'response.output_item.done': '#22c55e',
    'response.reasoning_summary_text.delta': '#a78bfa',
    'response.reasoning_summary_text.done': '#8b5cf6',
    'response.content_part.added': '#60a5fa',
    'response.content_part.done': '#3b82f6',
    'response.output_text.delta': '#e5e5e5',
    'response.output_text.done': '#a3a3a3',
    'response.function_call_arguments.delta': '#fbbf24',
    'response.function_call_arguments.done': '#f59e0b',
    'response.created': '#f472b6',
    'response.completed': '#ec4899',
    'response.done': '#ec4899',
    'response.in_progress': '#fb923c',
    'chat.completion.chunk': '#94a3b8',
    '[DONE]': '#ef4444',
};

const ROW_HEIGHT = 22;
const OVERSCAN = 10;
const LIST_HEIGHT = 360;

const SSERow = memo(
    ({
        entry,
        baseTime,
        isExpanded,
        onToggle,
    }: {
        entry: import('@/lib/sseDebugStore').SSEDebugEntry;
        baseTime: number;
        isExpanded: boolean;
        onToggle: () => void;
    }) => {
        const elapsed = ((entry.t - baseTime) / 1000).toFixed(2);
        const isInjected = entry.source === 'injected';
        const isDelta = entry.source === 'delta';
        const color = isInjected ? '#ef4444' : isDelta ? '#38bdf8' : eventTypeColors[entry.type || ''] || '#888';
        const bgColor = isInjected ? 'rgba(239,68,68,0.08)' : isDelta ? 'rgba(56,189,248,0.06)' : undefined;

        return (
            <div style={{ background: bgColor }}>
                <div style={{ display: 'flex', gap: 6, cursor: 'pointer', whiteSpace: 'nowrap', height: ROW_HEIGHT, alignItems: 'center' }} onClick={onToggle}>
                    <span style={{ color: '#6b7280', minWidth: 48, textAlign: 'right', flexShrink: 0 }}>{elapsed}s</span>
                    {isInjected && <span style={{ color: '#ef4444', fontSize: 9, fontWeight: 700, flexShrink: 0 }}>INJ</span>}
                    {isDelta && <span style={{ color: '#38bdf8', fontSize: 9, fontWeight: 700, flexShrink: 0 }}>Δ</span>}
                    <span style={{ color, fontWeight: 600, flexShrink: 0, overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: 260 }}>
                        {entry.type || '?'}
                    </span>
                    <span style={{ color: '#6b7280', overflow: 'hidden', textOverflow: 'ellipsis', flex: 1 }}>{entry.summary}</span>
                </div>
                {isExpanded && (
                    <pre
                        style={{
                            margin: '0 0 4px 54px',
                            padding: 6,
                            background: 'rgba(255,255,255,0.05)',
                            borderRadius: 4,
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-all',
                            fontSize: 10,
                            maxHeight: 200,
                            overflow: 'auto',
                            color: '#a3a3a3',
                        }}
                    >
                        {(() => {
                            try {
                                const d = entry.line.startsWith('data: ') ? entry.line.slice(6) : entry.line;
                                return JSON.stringify(JSON.parse(d), null, 2);
                            } catch {
                                return entry.line;
                            }
                        })()}
                    </pre>
                )}
            </div>
        );
    }
);
SSERow.displayName = 'SSERow';

const SSEDebugTab = memo(() => {
    const { entries, connected } = useSSEDebugState();
    const scrollRef = useRef<HTMLDivElement>(null);
    const [scrollTop, setScrollTop] = useState(0);
    const [autoScroll, setAutoScroll] = useState(true);
    const [expandedIdx, setExpandedIdx] = useState<number | null>(null);
    const userScrollingRef = useRef(false);

    useEffect(() => {
        connectSSEDebug();
        return () => disconnectSSEDebug();
    }, []);

    // Auto-scroll to bottom when new entries arrive
    useEffect(() => {
        if (autoScroll && scrollRef.current) {
            scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
        }
    }, [entries.length, autoScroll]);

    const onScroll = useCallback(() => {
        const el = scrollRef.current;
        if (!el) return;
        setScrollTop(el.scrollTop);
        // Detect user scrolling away from bottom → disable autoScroll
        const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 30;
        if (!atBottom && !userScrollingRef.current) {
            userScrollingRef.current = true;
            setAutoScroll(false);
        } else if (atBottom && userScrollingRef.current) {
            userScrollingRef.current = false;
            setAutoScroll(true);
        }
    }, []);

    const totalHeight = entries.length * ROW_HEIGHT;
    const startIdx = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN);
    const endIdx = Math.min(entries.length, Math.ceil((scrollTop + LIST_HEIGHT) / ROW_HEIGHT) + OVERSCAN);
    const baseTime = entries.length > 0 ? entries[0].t : 0;

    return (
        <>
            <div style={{ display: 'flex', gap: 10, marginBottom: 6, alignItems: 'center' }}>
                <span>
                    Status: <b style={{ color: connected ? '#4ade80' : '#ef4444' }}>{connected ? 'Connected' : 'Disconnected'}</b>
                </span>
                <span style={{ color: '#888' }}>{entries.length} events</span>
                <label style={{ display: 'flex', alignItems: 'center', gap: 4, cursor: 'pointer', color: '#888' }}>
                    <input
                        type="checkbox"
                        checked={autoScroll}
                        onChange={e => {
                            setAutoScroll(e.target.checked);
                            userScrollingRef.current = !e.target.checked;
                        }}
                        style={{ accentColor: '#4ade80' }}
                    />
                    Auto-scroll
                </label>
            </div>
            <div
                ref={scrollRef}
                onScroll={onScroll}
                style={{ flex: 1, overflow: 'auto', minHeight: 0, maxHeight: LIST_HEIGHT, borderTop: '1px solid rgba(255,255,255,0.1)' }}
            >
                {entries.length === 0 ? (
                    <div style={{ color: '#6b7280', textAlign: 'center', padding: '16px 0' }}>Waiting for SSE events… Send a message to start streaming.</div>
                ) : (
                    <div style={{ height: totalHeight, position: 'relative' }}>
                        <div style={{ position: 'absolute', top: startIdx * ROW_HEIGHT, left: 0, right: 0 }}>
                            {entries.slice(startIdx, endIdx).map((entry, i) => {
                                const idx = startIdx + i;
                                return (
                                    <SSERow
                                        key={idx}
                                        entry={entry}
                                        baseTime={baseTime}
                                        isExpanded={expandedIdx === idx}
                                        onToggle={() => setExpandedIdx(expandedIdx === idx ? null : idx)}
                                    />
                                );
                            })}
                        </div>
                    </div>
                )}
            </div>
        </>
    );
});
SSEDebugTab.displayName = 'SSEDebugTab';

// ─── Unified Debug Panel ───────────────────────────────────────────

const resizeHandleStyle: React.CSSProperties = {
    position: 'absolute',
    top: 0,
    bottom: 0,
    width: 6,
    cursor: 'col-resize',
    zIndex: 1,
};

// Thin always-mounted wrapper: subscribe ONLY to the (low-frequency) panel
// visibility. The heavy store subscriptions live in DebugPanelBody, which mounts
// only when the panel is open. Previously the always-mounted panel called
// useStreamDebugInfo (fires every smooth-stream frame) and, via ScrollDebugTab,
// useScrollDebugState (fires every scroll event) BEFORE the `if (!visible)`
// guard — so a hidden panel still re-rendered every frame during generation and
// every event during scroll.
export const DebugPanel = memo(() => {
    const { visible } = useDebugPanelState();
    if (!visible) return null;
    return <DebugPanelBody />;
});
DebugPanel.displayName = 'DebugPanel';

const DebugPanelBody = memo(() => {
    const { activeTab } = useDebugPanelState();
    const streamDebug = useStreamDebugInfo();
    const { geo, onDragStart, onResizeStart } = usePanelGeometry();

    // Chart width = panel width minus padding (12px * 2) minus a small margin
    const chartWidth = geo.width - 30;

    return createPortal(
        <div
            onMouseDown={onDragStart}
            style={{
                position: 'fixed',
                left: geo.x,
                top: geo.y,
                width: geo.width,
                zIndex: 99999,
                background: 'rgba(0,0,0,0.92)',
                color: '#e5e5e5',
                fontFamily: 'ui-monospace, "SF Mono", Monaco, monospace',
                fontSize: 11,
                lineHeight: 1.5,
                borderRadius: 8,
                padding: '8px 12px',
                pointerEvents: 'auto',
                maxHeight: 460,
                display: 'flex',
                flexDirection: 'column',
                boxShadow: '0 4px 24px rgba(0,0,0,0.5)',
            }}
        >
            {/* Left resize handle */}
            <div style={{ ...resizeHandleStyle, left: -2 }} onMouseDown={e => onResizeStart('resize-left', e)} />
            {/* Right resize handle */}
            <div style={{ ...resizeHandleStyle, right: -2 }} onMouseDown={e => onResizeStart('resize-right', e)} />

            {/* Header — drag handle + tabs */}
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
                <div data-drag-handle style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <span data-drag-handle style={{ fontWeight: 700, fontSize: 12 }}>
                        ⠿ Debug
                    </span>
                    <div style={{ display: 'flex', gap: 2 }}>
                        {tabs.map(tab => (
                            <button
                                key={tab.key}
                                onClick={() => setDebugPanelTab(tab.key)}
                                style={{
                                    background: activeTab === tab.key ? 'rgba(255,255,255,0.15)' : 'transparent',
                                    border: 'none',
                                    color: activeTab === tab.key ? '#fff' : '#888',
                                    borderRadius: 4,
                                    padding: '1px 10px',
                                    cursor: 'pointer',
                                    fontSize: 11,
                                    fontWeight: activeTab === tab.key ? 600 : 400,
                                    fontFamily: 'inherit',
                                }}
                            >
                                {tab.label}
                            </button>
                        ))}
                    </div>
                </div>
                {(activeTab === 'scroll' || activeTab === 'sse') && (
                    <button
                        onClick={activeTab === 'scroll' ? clearScrollLog : clearSSELog}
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
                )}
            </div>

            {/* Tab content */}
            {activeTab === 'stream' && <StreamDebugTab debug={streamDebug} chartWidth={chartWidth} />}
            {activeTab === 'scroll' && <ScrollDebugTab />}
            {activeTab === 'sse' && <SSEDebugTab />}
        </div>,
        document.body
    );
});
DebugPanelBody.displayName = 'DebugPanelBody';
