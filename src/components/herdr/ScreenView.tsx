// What a pane shows, live while on screen: for shells, for agents without a
// transcript, and for a look at what the chat can't say. A port of the iOS
// client's AgentScreen.

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeftRight, Command, Minus, Plus, Shrink, WrapText } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import type { AgentsStore } from '@/lib/herdr/agentsStore';
import { findPane, type HerdrPane } from '@/lib/herdr/models';
import {
    mouseFrom,
    mouseInput,
    pageKeyScrollsView,
    pastedText,
    terminalInput,
    WHEEL_NOTCH_PX,
    wheelGoesToApp,
    wheelInput,
    type TerminalInput,
    type TerminalMouse,
} from '@/lib/herdr/terminalKeys';
import {
    ContextMenu,
    ContextMenuCheckboxItem,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuTrigger,
} from '@/components/ui/context-menu';
import { readTextFromClipboard, writeTextToClipboard } from '@/lib/clipboard';
import { focusUnlessTyping, usePaneFocusRequest } from './paneFocus';
import {
    ansiLines,
    cursorFrom,
    fittingRules,
    reflow,
    rowKeys,
    screenBackground,
    spanColors,
    stripAnsi,
    textWidth,
    trimTrailingBlankLines,
    withCursor,
    type AnsiSpan,
    type TerminalCursor,
} from '@/lib/herdr/terminal';
import { changedRows, FOLLOW_INPUT_MS, scrollToShow } from '@/lib/herdr/screenFollow';
import { rowPitch, watchDevicePixelRatio } from '@/lib/herdr/rowPitch';
import { screenGrid } from '@/lib/herdr/screenGrid';
import { useTerminalFace } from './useTerminalFace';

/* eslint-disable @typescript-eslint/no-explicit-any */

const sleep = (ms: number, signal: AbortSignal) =>
    new Promise<void>(resolve => {
        const t = setTimeout(resolve, ms);
        signal.addEventListener('abort', () => (clearTimeout(t), resolve()), { once: true });
    });

export interface ScreenState {
    text: string;
    cols: number | null;
    rows: number | null;
    /**
     * The widest line seen since the pane opened, in cells: what the screen
     * is laid out for when herdr doesn't say its width. Never narrower, so a
     * streaming screen doesn't change its layout (or its fit size) whenever
     * its longest line scrolls off.
     */
    widest: number;
    /** Where the terminal's cursor is, when the pane's herdr says. */
    cursor: TerminalCursor | null;
    /** The mouse reports the app asked for, when the pane's herdr says. */
    mouse: TerminalMouse | null;
}

const EMPTY: ScreenState = { text: '', cols: null, rows: null, widest: 0, cursor: null, mouse: null };

const sameMouse = (a: TerminalMouse | null, b: TerminalMouse | null) => a === b || (!!a && !!b && a.tracking === b.tracking && a.sgr === b.sgr);

const sameCursor = (a: TerminalCursor | null, b: TerminalCursor | null) =>
    a === b || (!!a && !!b && a.row === b.row && a.col === b.col && a.visible === b.visible);

/**
 * The pane's screen, pushed over /ws/herdr/screen. An Alma that doesn't know
 * the socket leaves it silent, so a watchdog gives up after 6s and the feed
 * polls instead, trying the socket again every 30s.
 */
// eslint-disable-next-line react-refresh/only-export-components
export function useScreenFeed(
    store: AgentsStore,
    paneID: string,
    size: { cols: number; rows: number } | null = null,
): ScreenState & { wake: () => void; claimSize: () => void } {
    const [state, setState] = useState<ScreenState>(EMPTY);
    /** Ends the polling fallback's wait, so what was typed shows without it. */
    const wakeRef = useRef<() => void>(() => {});
    /**
     * The grid the view has room for (screenGrid.ts), sent on the socket when
     * it opens and when it changes, once it settles: the host holds the pane
     * at it while the view is open. `force` sends it unchanged, as when the
     * view takes the focus back from another viewer (Herdr.app).
     */
    const sizeRef = useRef(size);
    sizeRef.current = size;
    const sendSizeRef = useRef<(force: boolean) => void>(() => {});
    const sizeKey = size ? `${size.cols}x${size.rows}` : '';
    useEffect(() => {
        if (sizeKey) sendSizeRef.current(false);
    }, [sizeKey]);

    useEffect(() => {
        const abort = new AbortController();
        const signal = abort.signal;
        setState(EMPTY);

        const apply = (patch: { raw?: string; cols?: number | null; rows?: number | null; cursor?: unknown; mouse?: unknown }) =>
            setState(prev => {
                let next = prev;
                if (patch.raw !== undefined) {
                    // A read without one says nothing about it: an older herdr's.
                    const cursor = cursorFrom(patch.cursor);
                    if (!sameCursor(cursor, prev.cursor)) next = { ...next, cursor };
                    const mouse = mouseFrom(patch.mouse);
                    if (!sameMouse(mouse, prev.mouse)) next = { ...next, mouse };
                }
                if (typeof patch.cols === 'number' && patch.cols !== prev.cols) next = { ...next, cols: patch.cols };
                if (typeof patch.rows === 'number' && patch.rows !== prev.rows) next = { ...next, rows: patch.rows };
                if (patch.raw !== undefined) {
                    const text = trimTrailingBlankLines(patch.raw);
                    if (text !== prev.text) {
                        const widest = stripAnsi(text)
                            .split('\n')
                            .reduce((w, l) => Math.max(w, textWidth(l)), prev.widest);
                        next = { ...next, text, widest };
                    }
                }
                return next;
            });

        const poll = async (size: boolean) => {
            if (size) {
                try {
                    const res = await store.rpc('pane.layout', { pane_id: paneID });
                    const rect = (res?.layout?.panes ?? []).find((p: any) => p?.pane_id === paneID)?.rect;
                    if (rect) apply({ cols: rect.width, rows: rect.height });
                } catch {
                    /* sized by the next push */
                }
            }
            try {
                const res = await store.rpc('pane.read', { pane_id: paneID, source: 'visible', format: 'ansi', cursor: true });
                if (typeof res?.read?.text === 'string') apply({ raw: res.read.text, cursor: res.read.cursor, mouse: res.read.mouse });
            } catch {
                /* tried again shortly */
            }
        };

        const follow = () =>
            new Promise<'gone' | 'dropped' | 'unsupported'>(resolve => {
                let heard = false;
                let seq = 0;
                let ws: WebSocket;
                try {
                    ws = store.backend.socket(`/ws/herdr/screen?pane=${encodeURIComponent(paneID)}`);
                } catch {
                    resolve('unsupported');
                    return;
                }
                const watchdog = setTimeout(() => !heard && ws.close(), 6000);
                let sentSize = '';
                let settle: ReturnType<typeof setTimeout> | undefined;
                const sendSize = (force: boolean) => {
                    const want = sizeRef.current;
                    if (!want || ws.readyState !== WebSocket.OPEN) return;
                    const key = `${want.cols}x${want.rows}`;
                    if (key === sentSize && !force) return;
                    try {
                        ws.send(JSON.stringify({ type: 'size', cols: want.cols, rows: want.rows }));
                        sentSize = key;
                    } catch {
                        /* closing */
                    }
                };
                ws.onopen = () => sendSize(true);
                sendSizeRef.current = force => {
                    clearTimeout(settle);
                    settle = setTimeout(() => sendSize(force), 60);
                };
                const end = (how: 'gone' | 'dropped' | 'unsupported') => {
                    clearTimeout(watchdog);
                    clearTimeout(settle);
                    sendSizeRef.current = () => {};
                    signal.removeEventListener('abort', onAbort);
                    ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
                    if (ws.readyState <= WebSocket.OPEN) ws.close();
                    resolve(how);
                };
                const onAbort = () => end('gone');
                signal.addEventListener('abort', onAbort, { once: true });
                ws.onmessage = ev => {
                    let j: any;
                    try {
                        j = JSON.parse(String(ev.data));
                    } catch {
                        return;
                    }
                    if (j?.type === 'screen') {
                        heard = true;
                        const n = typeof j.seq === 'number' ? j.seq : seq + 1;
                        if (n <= seq) return;
                        seq = n;
                        apply({ cols: j.cols, rows: j.rows, raw: j.read?.text ?? '', cursor: j.cursor ?? j.read?.cursor, mouse: j.read?.mouse });
                    } else if (j?.type === 'closed') {
                        end('gone');
                    }
                };
                ws.onclose = () => end(heard ? 'dropped' : 'unsupported');
            });

        void (async () => {
            // Something on screen right away, whichever way the rest arrives.
            await poll(true);
            let pushRetry = 0;
            let polls = 0;
            while (!signal.aborted) {
                if (Date.now() >= pushRetry) {
                    const how = await follow();
                    if (how === 'gone' || signal.aborted) return;
                    if (how === 'dropped') {
                        await sleep(500, signal);
                        continue;
                    }
                    pushRetry = Date.now() + 30_000;
                }
                polls++;
                await poll(polls % 10 === 0);
                const working = findPane(store.getState().snapshot, paneID)?.agentStatus === 'working';
                const nap = new AbortController();
                const stop = () => nap.abort();
                signal.addEventListener('abort', stop, { once: true });
                wakeRef.current = () => setTimeout(stop, 40);
                await sleep(working ? 700 : 1400, nap.signal);
                wakeRef.current = () => {};
                signal.removeEventListener('abort', stop);
            }
        })();
        return () => abort.abort();
    }, [store, paneID]);

    const wake = useCallback(() => wakeRef.current(), []);
    const claimSize = useCallback(() => sendSizeRef.current(true), []);
    return useMemo(() => ({ ...state, wake, claimSize }), [state, wake, claimSize]);
}

type CursorLook = 'block' | 'outline';

/**
 * One row. Drawn again only when what it draws changes (`sig`), or, on the
 * cursor's row, how the cursor looks: a streaming screen repaints the rows
 * that changed and leaves the rest alone. A run with a background is a box
 * the full height of the row (`pitch`), so a painted screen has no seams
 * between rows.
 */
const TerminalRow = memo(
    function TerminalRow({ spans, cursor, blink, pitch }: { spans: AnsiSpan[]; sig: string; cursor?: CursorLook; blink?: boolean; pitch: number }) {
        const box = { display: 'inline-block', height: pitch, verticalAlign: 'top' } as const;
        return (
            <div style={{ height: pitch }}>
                {spans.map((s, k) => {
                    const c = spanColors(s.style);
                    if (s.style.cursor) {
                        const fg = c.color ?? 'var(--foreground)';
                        const bg = c.background ?? 'var(--background)';
                        return (
                            <span
                                key={k}
                                data-terminal-cursor
                                className={cursor === 'block' ? cn('herdr-cursor-block', blink && 'herdr-cursor-blink') : 'herdr-cursor-outline'}
                                style={
                                    {
                                        ...box,
                                        '--cell-fg': fg,
                                        '--cell-bg': c.background ?? 'transparent',
                                        '--cursor-fg': bg,
                                        '--cursor-bg': fg,
                                        color: cursor === 'block' ? undefined : c.color,
                                        background: cursor === 'block' ? undefined : c.background,
                                        fontWeight: s.style.bold ? 600 : undefined,
                                        fontStyle: s.style.italic ? 'italic' : undefined,
                                        textDecoration: s.style.underline ? 'underline' : undefined,
                                    } as React.CSSProperties
                                }
                            >
                                {s.text}
                            </span>
                        );
                    }
                    return (
                        <span
                            key={k}
                            style={{
                                ...(c.background ? box : null),
                                color: c.color,
                                background: c.background,
                                opacity: c.opacity,
                                fontWeight: s.style.bold ? 600 : undefined,
                                fontStyle: s.style.italic ? 'italic' : undefined,
                                textDecoration: s.style.underline ? 'underline' : undefined,
                            }}
                        >
                            {s.text}
                        </span>
                    );
                })}
            </div>
        );
    },
    (a, b) => a.sig === b.sig && a.cursor === b.cursor && a.blink === b.blink && a.pitch === b.pitch
);

/** The display's scale, followed as the window moves between screens. */
function useDevicePixelRatio(): number {
    const [dpr, setDpr] = useState(() => (typeof window === 'undefined' ? 1 : window.devicePixelRatio || 1));
    useEffect(() => watchDevicePixelRatio(setDpr), []);
    return dpr;
}

/** ANSI text drawn in the terminal face, one row per line. */
export const TerminalText = memo(function TerminalText({
    raw,
    fontSize,
    fontFamily,
    cursor = 'block',
    blink = false,
    className,
}: {
    raw: string;
    fontSize?: number;
    /** A `font-family` stack; Settings → Terminal's face when left out. */
    fontFamily?: string;
    /** How a cell marked by `withCursor` is drawn: a block while the screen has the keys. */
    cursor?: CursorLook;
    blink?: boolean;
    className?: string;
}) {
    const face = useTerminalFace();
    const dpr = useDevicePixelRatio();
    const size = fontSize ?? face.fontSize;
    const pitch = rowPitch(size, dpr);
    const rows = useMemo(() => {
        const lines = ansiLines(raw);
        const keys = rowKeys(lines);
        return lines.map((spans, i) => ({ spans, ...keys[i], hasCursor: spans.some(s => s.style.cursor) }));
    }, [raw]);
    return (
        <div
            data-terminal-text
            className={cn('select-text whitespace-pre', className)}
            style={{ fontSize: size, lineHeight: `${pitch}px`, fontFamily: fontFamily ?? face.fontFamily, fontVariantLigatures: 'none' }}
        >
            {rows.map(r => (
                <TerminalRow
                    key={r.key}
                    sig={r.sig}
                    spans={r.spans}
                    cursor={r.hasCursor ? cursor : undefined}
                    blink={r.hasCursor ? blink : undefined}
                    pitch={pitch}
                />
            ))}
        </div>
    );
});

/** Keys a terminal agent needs that the command line can't type. */
const KEYS: { label: string; keys: string[] }[] = [
    { label: 'esc', keys: ['esc'] },
    { label: '⌃C', keys: ['ctrl+c'] },
    { label: '⇧⇥', keys: ['shift+tab'] },
    { label: '⇥', keys: ['tab'] },
    { label: '↑', keys: ['up'] },
    { label: '↓', keys: ['down'] },
    { label: '←', keys: ['left'] },
    { label: '→', keys: ['right'] },
    { label: '⏎', keys: ['enter'] },
    { label: '⌫', keys: ['backspace'] },
];

export function KeyStrip({ send }: { send: (keys: string[]) => void }) {
    return (
        <div className="flex gap-1.5 overflow-x-auto px-0.5 py-0.5 animate-in fade-in slide-in-from-bottom-1">
            {KEYS.map(k => (
                <button
                    key={k.label}
                    type="button"
                    onClick={() => send(k.keys)}
                    className="min-w-[38px] shrink-0 rounded-full border border-border/70 bg-background px-3 py-1 font-mono text-[12px] font-medium text-foreground transition-[background-color,transform] duration-150 ease-out hover:bg-muted active:scale-[0.94]"
                >
                    {k.label}
                </button>
            ))}
        </div>
    );
}

/** The round "keys" toggle beside a composer. */
export function KeysToggle({ on, onToggle }: { on: boolean; onToggle: () => void }) {
    const { t } = useI18n();
    return (
        <Button
            type="button"
            variant="ghost"
            size="icon"
            onClick={onToggle}
            aria-label={t(on ? 'herdr.screen.hideKeys' : 'herdr.screen.showKeys')}
            title={t(on ? 'herdr.screen.hideKeys' : 'herdr.screen.showKeys')}
            className={cn('shrink-0 rounded-full', on && 'bg-primary text-primary-foreground hover:bg-primary/90 hover:text-primary-foreground')}
        >
            <Command className="size-4" />
        </Button>
    );
}

type WidthMode = 'reflow' | 'original' | 'fit';

/** Lines of history read when the user scrolls up past the screen (Discord: Margma). */
const HISTORY_LINES = 500;

const MODE_KEY = 'alma.herdr.screen.width';
/** As much as the composer sends. */
const MAX_FILE = 30_000_000;
const SIZE_KEY = 'alma.herdr.screen.fontSize';
/** Whether a right-click goes to an app that takes the mouse, as herdr's "Send right-clicks to pane". */
const RIGHT_CLICK_KEY = 'alma.herdr.screen.rightClickToApp';

function stored<T>(key: string, fallback: T, valid: (v: any) => boolean): T {
    try {
        const v = JSON.parse(localStorage.getItem(key) ?? 'null');
        return valid(v) ? v : fallback;
    } catch {
        return fallback;
    }
}

function store_(key: string, v: unknown) {
    try {
        localStorage.setItem(key, JSON.stringify(v));
    } catch {
        /* a per-window preference */
    }
}

/**
 * Scrolls `el` so what a key press changed is in view: the cursor's row
 * when the app shows the cursor (a shell, an editor), else the rows that
 * changed (a picker's selection, a screen that just opened; its top when
 * all of it doesn't fit). False when there is nothing to follow.
 */
function followAnswer(el: HTMLElement, before: string[], rows: string[], line: number): boolean {
    const text = el.querySelector('[data-terminal-text]');
    if (!text) return false;
    let first: Element | null = null;
    let last: Element | null = null;
    const cursor = text.querySelector('[data-terminal-cursor]');
    if (cursor) first = last = cursor.parentElement;
    else {
        const changed = changedRows(before, rows);
        if (!changed) return false;
        first = text.children[changed[0]] ?? null;
        last = text.children[Math.min(changed[1], text.children.length - 1)] ?? null;
    }
    if (!first || !last) return false;
    const origin = el.getBoundingClientRect().top - el.scrollTop;
    const top = first.getBoundingClientRect().top - origin;
    const bottom = last.getBoundingClientRect().bottom - origin;
    const to = scrollToShow(top, bottom, el.scrollTop, el.clientHeight, line);
    if (to !== null) el.scrollTop = to;
    return true;
}

export function ScreenView({ store, pane, autoFocus }: { store: AgentsStore; pane: HerdrPane; autoFocus?: boolean }) {
    const { t } = useI18n();
    const face = useTerminalFace();
    const [mode, setMode] = useState<WidthMode>(() => stored(MODE_KEY, 'reflow', v => v === 'reflow' || v === 'original' || v === 'fit'));
    /** A size picked here (⌘= ⌘-); otherwise Settings → Terminal's. */
    const [pickedSize, setPickedSize] = useState<number | null>(() => stored<number | null>(SIZE_KEY, null, v => typeof v === 'number' && v >= 8 && v <= 24));
    const fontSize = pickedSize ?? face.fontSize;
    const [viewport, setViewport] = useState(0);
    const [focused, setFocused] = useState(false);
    const [composing, setComposing] = useState(false);
    const scroller = useRef<HTMLDivElement>(null);
    /** Where the keyboard goes: the screen is the terminal, with no field of its own to type in. */
    const input = useRef<HTMLTextAreaElement>(null);
    const probe = useRef<HTMLSpanElement>(null);
    /** One cell's width per point of font size. */
    const [cell, setCell] = useState(0.6);
    /** The text's height: the scroller's, less its padding (pt-3 pb-4). */
    const [height, setHeight] = useState(0);
    const dpr = useDevicePixelRatio();
    // The pane takes the grid this view holds (the host keeps it there while
    // the view is open), so a full-screen program's last row is in view.
    const grid = useMemo(() => screenGrid(viewport, height, fontSize, cell, dpr, mode === 'fit'), [viewport, height, fontSize, cell, dpr, mode]);
    const feed = useScreenFeed(store, pane.id, grid);
    /**
     * The screen with history above it, read once when the user scrolls up
     * past the top. The feed carries only the screen: reading history on every
     * push would scroll a full-screen app each time. Back at the bottom the
     * view is live again.
     */
    const [history, setHistory] = useState<string | null>(null);
    const loadingHistory = useRef(false);
    const feedLines = useRef(0);
    feedLines.current = feed.text ? feed.text.split('\n').length : 0;
    const keepFromBottom = useRef<number | null>(null);
    /** Wheel travel not yet sent to the app as a whole notch. */
    const wheelRest = useRef(0);

    useEffect(() => setHistory(null), [pane.id]);

    const loadHistory = () => {
        const el = scroller.current;
        if (!el || history !== null || loadingHistory.current) return;
        loadingHistory.current = true;
        void (async () => {
            try {
                // herdr reads `lines` only from `recent`; `visible` is the screen whatever it's asked.
                // An app's own history (pi's) comes only as plain text, so colors are tried first.
                const read = async (format: 'ansi' | 'text') => {
                    const res = await store.rpc('pane.read', { pane_id: pane.id, source: 'recent', format, lines: HISTORY_LINES });
                    return typeof res?.read?.text === 'string' ? trimTrailingBlankLines(res.read.text) : '';
                };
                // Only worth showing when there is more than the screen.
                const more = (s: string) => s.split('\n').length > feedLines.current;
                let text = await read('ansi');
                if (!more(text)) text = await read('text');
                if (more(text)) {
                    keepFromBottom.current = el.scrollHeight - el.scrollTop;
                    setHistory(text);
                }
            } catch {
                /* an older Alma or herdr reads the screen only */
            } finally {
                loadingHistory.current = false;
            }
        })();
    };

    // Measured again whenever the probe's width changes: a terminal face that loads after the
    // view opened left the cell the fallback font's, so Fit didn't fill the view until a resize.
    useLayoutEffect(() => {
        const el = probe.current;
        if (!el) return;
        const measure = () => {
            const w = el.getBoundingClientRect().width;
            if (w) setCell(w / 10 / fontSize);
        };
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        return () => ro.disconnect();
    }, [fontSize, face.fontFamily]);

    useEffect(() => {
        const el = scroller.current;
        if (!el) return;
        const ro = new ResizeObserver(() => {
            setViewport(el.clientWidth - 32);
            setHeight(el.clientHeight - 28);
        });
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    useEffect(() => {
        if (autoFocus) input.current?.focus();
    }, [autoFocus, pane.id]);
    // Picked in the sidebar: a terminal takes the keys, as a chat's composer does.
    usePaneFocusRequest(pane.id, () => focusUnlessTyping(input.current));

    const columns = feed.cols ?? Math.max(feed.widest, 80);
    const fitSize = viewport > 0 ? Math.min(22, Math.max(5, viewport / (columns * cell))) : fontSize;
    const shownSize = mode === 'fit' ? fitSize : fontSize;
    const line = rowPitch(shownSize, dpr);
    const windowColumns = viewport > 0 ? Math.floor(viewport / (fontSize * cell)) : columns;

    const shown = history ?? feed.text;
    /** The cursor, on the live screen only: history has scrolled it out of place. */
    const cursor = history === null && feed.cursor?.visible ? feed.cursor : null;

    const raw = useMemo(() => {
        if (!shown) return '';
        const marked = cursor && (!feed.rows || cursor.row < feed.rows) ? withCursor(shown, cursor.row, cursor.col) : shown;
        if (mode === 'reflow' && windowColumns < columns) return reflow(marked, columns, windowColumns);
        return fittingRules(marked, columns);
    }, [shown, cursor, feed.rows, mode, columns, windowColumns]);
    /** A full-screen app's painted background, carried to the view's edges. */
    const paint = useMemo(() => (shown ? screenBackground(ansiLines(shown)) : undefined), [shown]);

    // Follow the bottom, as a terminal does, unless the user scrolled up.
    const pinned = useRef(true);
    /**
     * Where the view was after the last scroll or redraw. A scroll event that
     * comes with the content's height unchanged since then is the user's (the
     * wheel, the scrollbar, a page key); one from the content changing (a
     * frame shorter than the last clamps the view) is not, and must not load
     * history: that left a streaming screen stuck on a page of old text.
     */
    const lastScroll = useRef({ top: 0, height: 0 });
    /** When a key last went to the app: the redraw that answers it is followed. */
    const lastInput = useRef(0);
    /** The rows drawn last, to see which ones a redraw changed. */
    const drawnRows = useRef<string[]>([]);
    useLayoutEffect(() => {
        const el = scroller.current;
        if (!el) return;
        const rows = raw ? raw.split('\n') : [];
        const before = drawnRows.current;
        drawnRows.current = rows;
        if (keepFromBottom.current !== null) {
            // History went in above: keep what the user was looking at in place.
            el.scrollTop = el.scrollHeight - keepFromBottom.current;
            keepFromBottom.current = null;
        } else if (history === null && Date.now() - lastInput.current < FOLLOW_INPUT_MS && followAnswer(el, before, rows, line)) {
            // The pane is often taller than the view: what a key changed is where the user looks
            // (a picker's selection, a screen that just opened), not the bottom.
            pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
        } else if (pinned.current) el.scrollTop = el.scrollHeight;
        lastScroll.current = { top: el.scrollTop, height: el.scrollHeight };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [raw, line]);

    /** Page Up / Page Down on the view: a screenful less two lines, into history past the top, back to live past the end. */
    const pageView = (dir: 'up' | 'down') => {
        const el = scroller.current;
        if (!el) return;
        const step = Math.max(line, el.clientHeight - 2 * line);
        if (dir === 'up') {
            // The scroll event that follows unpins the view, and loads history once it reaches the top.
            if (el.scrollTop <= 0) loadHistory();
            else el.scrollTop = Math.max(0, el.scrollTop - step);
            return;
        }
        if (el.scrollHeight - el.scrollTop - el.clientHeight < 2) {
            if (history !== null) setHistory(null);
            pinned.current = true;
            return;
        }
        el.scrollTop += step;
    };

    const setSize = (s: number | null) => {
        const v = s === null ? null : Math.min(24, Math.max(8, Math.round(s)));
        setPickedSize(v);
        store_(SIZE_KEY, v);
    };
    const pickMode = (m: WidthMode) => {
        setMode(m);
        store_(MODE_KEY, m);
    };

    // Keys go one call after another, in the order pressed; whatever piles up
    // while a call is out goes together in the next.
    const queue = useRef<TerminalInput[]>([]);
    const sending = useRef(false);
    const send = (next: TerminalInput) => {
        setHistory(null);
        pinned.current = true;
        lastInput.current = Date.now();
        const last = queue.current.at(-1);
        if (last && 'text' in last && 'text' in next) last.text += next.text;
        else if (last && 'keys' in last && 'keys' in next) last.keys.push(...next.keys);
        else queue.current.push(next);
        if (sending.current) return;
        sending.current = true;
        void (async () => {
            for (let item = queue.current.shift(); item; item = queue.current.shift()) {
                try {
                    if ('keys' in item) await store.sendKeys(pane, item.keys);
                    else await store.sendText(pane, item.text);
                } catch {
                    /* the screen shows what landed */
                }
                feed.wake();
            }
            sending.current = false;
        })();
    };

    // A pasted or dropped file (a screenshot, say) goes up to the pane's
    // computer and its path is pasted, as a terminal pastes a dropped file's:
    // Claude Code and the like take an image's path as the image.
    const [uploading, setUploading] = useState<string | null>(null);
    const [uploadError, setUploadError] = useState<string | null>(null);
    const sendFiles = (files: File[]) => {
        const usable = files.filter(f => f.size > 0 && f.size <= MAX_FILE);
        const tooBig = files.find(f => f.size > MAX_FILE);
        setUploadError(tooBig ? t('herdr.composer.tooBig', { name: tooBig.name }) : null);
        if (!usable.length) return;
        setUploading(usable[0].name || 'image');
        void (async () => {
            const paths: string[] = [];
            for (const file of usable) {
                const image = file.type.startsWith('image/');
                const pasted = image && (!file.name || file.name === 'image.png');
                try {
                    paths.push(await store.upload(file, file.type || 'application/octet-stream', pasted ? undefined : file.name));
                } catch (e) {
                    setUploadError(e instanceof Error ? e.message : String(e));
                }
            }
            setUploading(null);
            if (!paths.length) return;
            // A path with a space in it is quoted, so it stays one path; pasted, so the app takes it as a drop.
            const text = paths.map(p => (p.includes(' ') ? `"${p}"` : p)).join(' ') + ' ';
            send({ text: `\x1b[200~${text}\x1b[201~` });
        })();
    };

    const typed = (el: HTMLTextAreaElement) => {
        if (el.value) send({ text: el.value });
        el.value = '';
    };

    const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
        // ⌘= ⌘- ⌘0 size the text, as in a terminal window.
        if (e.metaKey && !e.ctrlKey && !e.altKey && mode !== 'fit' && ['=', '+', '-', '0'].includes(e.key)) {
            e.preventDefault();
            e.stopPropagation();
            setSize(e.key === '0' ? null : fontSize + (e.key === '-' ? -1 : 1));
            return;
        }
        const page = pageKeyScrollsView(e.nativeEvent, pane, history !== null || !pinned.current);
        if (page) {
            e.preventDefault();
            e.stopPropagation();
            pageView(page);
            return;
        }
        const out = terminalInput(e.nativeEvent);
        if (!out) return;
        e.preventDefault();
        e.stopPropagation();
        send(out);
    };

    /** A click on the screen types into it, unless it was to select text to copy. */
    const focusUnlessSelecting = () => {
        const sel = window.getSelection();
        if (sel && !sel.isCollapsed && scroller.current?.contains(sel.anchorNode)) return;
        input.current?.focus({ preventScroll: true });
    };

    const [rightToApp, setRightToApp] = useState<boolean>(() => stored(RIGHT_CLICK_KEY, false, v => typeof v === 'boolean'));
    /**
     * The app takes clicks and drags (gitpane's divider, a TUI's buttons) when
     * it asked for mouse reports and the view shows its screen cell for cell:
     * not history, not rewrapped to the window. Shift or Option held selects
     * text instead, as in Terminal.app and iTerm2.
     */
    const appMouse = history === null && !(mode === 'reflow' && windowColumns < columns) ? feed.mouse : null;
    const takesMouse = (e: { shiftKey: boolean; altKey: boolean }) => !!appMouse && !e.shiftKey && !e.altKey;
    /** The 1-based cell under a point of the screen, or null off it. */
    const cellAt = (x: number, y: number): { col: number; row: number } | null => {
        const text = scroller.current?.querySelector('[data-terminal-text]');
        if (!text) return null;
        const r = text.getBoundingClientRect();
        const width = shownSize * cell;
        if (width <= 0 || line <= 0) return null;
        const col = Math.floor((x - r.left) / width) + 1;
        const row = Math.floor((y - r.top) / line) + 1;
        if (col < 1 || row < 1) return null;
        return { col: Math.min(col, columns), row: feed.rows ? Math.min(row, feed.rows) : row };
    };
    const mods = (e: { shiftKey: boolean; altKey: boolean; ctrlKey: boolean }) => ({ shift: e.shiftKey, alt: e.altKey, ctrl: e.ctrlKey });
    /** The cell the last report was for, so a motion within one cell sends nothing. */
    const lastMouseCell = useRef('');
    const sendMouse = (event: 'press' | 'release' | 'move', button: 0 | 1 | 2 | null, e: MouseEvent | React.MouseEvent) => {
        if (!appMouse) return;
        const at = cellAt(e.clientX, e.clientY);
        if (!at) return;
        const key = `${at.col},${at.row}`;
        if (event === 'move' && key === lastMouseCell.current) return;
        lastMouseCell.current = key;
        const bytes = mouseInput(appMouse, event, button, at.col, at.row, mods(e));
        if (bytes) send({ text: bytes });
    };
    const onMouseDown = (e: React.MouseEvent) => {
        const button = e.button === 0 ? 0 : e.button === 1 ? 1 : e.button === 2 ? 2 : null;
        if (button === null || !takesMouse(e) || (button === 2 && !rightToApp)) return;
        // Not a text selection: the app draws what a click or drag does.
        e.preventDefault();
        input.current?.focus({ preventScroll: true });
        lastMouseCell.current = '';
        sendMouse('press', button, e);
        const move = (ev: MouseEvent) => sendMouse('move', button, ev);
        const up = (ev: MouseEvent) => {
            if (ev.button !== e.button) return;
            window.removeEventListener('mousemove', move);
            window.removeEventListener('mouseup', up, true);
            lastMouseCell.current = '';
            sendMouse('release', button, ev);
        };
        window.addEventListener('mousemove', move);
        window.addEventListener('mouseup', up, true);
    };
    const selectionText = () => {
        const sel = window.getSelection();
        return sel && !sel.isCollapsed && scroller.current?.contains(sel.anchorNode) ? sel.toString() : '';
    };
    const [menuCopy, setMenuCopy] = useState('');

    const MODES: { mode: WidthMode; icon: typeof WrapText; label: string }[] = [
        { mode: 'reflow', icon: WrapText, label: t('herdr.screen.reflow') },
        { mode: 'original', icon: ArrowLeftRight, label: t('herdr.screen.original') },
        { mode: 'fit', icon: Shrink, label: t('herdr.screen.fit') },
    ];
    const ModeIcon = MODES.find(m => m.mode === mode)!.icon;

    return (
        <div
            className="relative flex min-h-0 flex-1 flex-col"
            onDragOver={e => {
                if (e.dataTransfer.types.includes('Files')) e.preventDefault();
            }}
            onDrop={e => {
                if (!e.dataTransfer.files.length) return;
                e.preventDefault();
                sendFiles(Array.from(e.dataTransfer.files));
                input.current?.focus({ preventScroll: true });
            }}
        >
            <span ref={probe} aria-hidden className="pointer-events-none invisible absolute whitespace-pre" style={{ fontSize, fontFamily: face.fontFamily }}>
                0000000000
            </span>
            <ContextMenu>
                <ContextMenuTrigger asChild>
                    <div
                        ref={scroller}
                        onMouseUp={focusUnlessSelecting}
                        onMouseDown={onMouseDown}
                        onMouseMove={e => {
                            // An app that tracks all motion (a hover) hears it with no button held as well.
                            if (appMouse?.tracking === 'any' && e.buttons === 0 && takesMouse(e)) sendMouse('move', null, e);
                        }}
                        onContextMenu={e => {
                            // The press went to the app; no menu over it.
                            if (rightToApp && takesMouse(e)) {
                                e.preventDefault();
                                return;
                            }
                            setMenuCopy(selectionText());
                        }}
                        onScroll={e => {
                            const el = e.currentTarget;
                            const last = lastScroll.current;
                            lastScroll.current = { top: el.scrollTop, height: el.scrollHeight };
                            const byUser = el.scrollHeight === last.height;
                            const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
                            // A redraw can bring the view nearer the bottom, never take it away from it.
                            pinned.current = byUser ? nearBottom : pinned.current || nearBottom;
                            if (byUser && el.scrollTop <= 0 && el.scrollTop < last.top) loadHistory();
                        }}
                        onWheel={e => {
                            const el = e.currentTarget;
                            const atTop = el.scrollTop <= 0;
                            const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 2;
                            if (wheelGoesToApp(pane) && history === null) {
                                // Past the view's own edge the wheel scrolls the app, as in herdr's window.
                                if (!(e.deltaY < 0 ? atTop : e.deltaY > 0 && atBottom)) return;
                                const px = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaMode === 2 ? e.deltaY * el.clientHeight : e.deltaY;
                                wheelRest.current += px;
                                const notches = Math.trunc(wheelRest.current / WHEEL_NOTCH_PX);
                                if (notches === 0) return;
                                wheelRest.current -= notches * WHEEL_NOTCH_PX;
                                send({ text: wheelInput(notches) });
                                return;
                            }
                            // A screen that fits never scrolls, so ask on the wheel too.
                            if (e.deltaY < 0 && atTop) loadHistory();
                            // Scrolling on past the end goes back to the live screen.
                            else if (e.deltaY > 0 && history !== null && atBottom) setHistory(null);
                        }}
                        // A stable gutter: a scrollbar coming and going would change the width, so the
                        // reflow, so the height, so the scrollbar again, redrawing the screen in a loop.
                        style={{ scrollbarGutter: 'stable', background: paint?.background, color: paint?.color }}
                        className={cn('min-h-0 flex-1 overflow-y-auto px-4 pt-3 pb-4', mode === 'original' ? 'overflow-x-auto' : 'overflow-x-hidden')}
                    >
                        {shown ? (
                            <TerminalText
                                raw={raw}
                                fontSize={shownSize}
                                fontFamily={face.fontFamily}
                                cursor={focused ? 'block' : 'outline'}
                                blink={face.cursorBlink}
                            />
                        ) : (
                            <div className="pt-10 text-center text-[12.5px] text-muted-foreground">{t('herdr.screen.loading')}</div>
                        )}
                    </div>
                </ContextMenuTrigger>
                <ContextMenuContent className="w-56">
                    <ContextMenuItem className="focus:bg-muted focus:text-foreground" disabled={!menuCopy} onSelect={() => void writeTextToClipboard(menuCopy)}>
                        {t('herdr.screen.copy')}
                    </ContextMenuItem>
                    <ContextMenuItem
                        className="focus:bg-muted focus:text-foreground"
                        onSelect={() =>
                            void readTextFromClipboard().then(text => {
                                if (text) send({ text: pastedText(text) });
                                input.current?.focus({ preventScroll: true });
                            })
                        }
                    >
                        {t('herdr.screen.paste')}
                    </ContextMenuItem>
                    <ContextMenuSeparator />
                    <ContextMenuCheckboxItem
                        className="focus:bg-muted focus:text-foreground"
                        checked={rightToApp}
                        onCheckedChange={on => {
                            setRightToApp(on);
                            store_(RIGHT_CLICK_KEY, on);
                        }}
                    >
                        {t('herdr.screen.rightClickToApp')}
                    </ContextMenuCheckboxItem>
                </ContextMenuContent>
            </ContextMenu>

            <div className="absolute top-2.5 right-4 flex items-center gap-1 rounded-full border border-border/70 bg-background/90 p-0.5 shadow-sm backdrop-blur">
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    className="rounded-full"
                    disabled={mode === 'fit'}
                    onClick={() => setSize(fontSize - 1)}
                    aria-label={t('herdr.screen.smaller')}
                >
                    <Minus className="size-3" />
                </Button>
                <span className="w-9 text-center text-[11px] tabular-nums text-muted-foreground">{Math.round(shownSize)} pt</span>
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    className="rounded-full"
                    disabled={mode === 'fit'}
                    onClick={() => setSize(fontSize + 1)}
                    aria-label={t('herdr.screen.larger')}
                >
                    <Plus className="size-3" />
                </Button>
                <Popover>
                    <PopoverTrigger asChild>
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-xs"
                            className="rounded-full"
                            aria-label={t('herdr.screen.width')}
                            title={t('herdr.screen.width')}
                        >
                            <ModeIcon className="size-3.5" />
                        </Button>
                    </PopoverTrigger>
                    <PopoverContent align="end" className="w-48 p-1">
                        {MODES.map(m => (
                            <button
                                key={m.mode}
                                type="button"
                                onClick={() => pickMode(m.mode)}
                                className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-[13px] hover:bg-muted"
                            >
                                <m.icon className="size-3.5 text-muted-foreground" />
                                <span className="flex-1 text-left">{m.label}</span>
                                {mode === m.mode && <span className="size-1.5 rounded-full bg-primary" />}
                            </button>
                        ))}
                    </PopoverContent>
                </Popover>
            </div>

            {/* Invisible but for text an input method is still composing, shown where it will land. */}
            <textarea
                ref={input}
                aria-label={t('herdr.screen.terminalInput')}
                rows={1}
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
                onFocus={() => {
                    setFocused(true);
                    // The size is this view's again after another viewer's.
                    feed.claimSize();
                }}
                onBlur={() => setFocused(false)}
                onKeyDown={onKeyDown}
                onInput={e => !(e.nativeEvent as InputEvent).isComposing && typed(e.currentTarget)}
                onCompositionStart={() => setComposing(true)}
                onCompositionEnd={e => {
                    setComposing(false);
                    typed(e.currentTarget);
                }}
                onPaste={e => {
                    e.preventDefault();
                    const files = Array.from(e.clipboardData.files);
                    const text = e.clipboardData.getData('text/plain');
                    // A copied image comes with its file name as text too: the image is what was meant.
                    if (files.length) sendFiles(files);
                    else if (text) send({ text: pastedText(text) });
                }}
                style={{ fieldSizing: 'content' } as React.CSSProperties}
                className={cn(
                    'absolute bottom-3 left-4 max-w-[60%] resize-none overflow-hidden rounded-md font-mono text-[13px] leading-5 outline-none',
                    composing ? 'border border-border bg-popover px-2 py-1 text-foreground shadow-sm' : 'pointer-events-none h-px w-px opacity-0'
                )}
            />
            {(uploading || uploadError) && (
                <div
                    className={cn(
                        'absolute top-2.5 left-4 max-w-[60%] truncate rounded-full border border-border/70 bg-background/90 px-3 py-1 text-[11.5px] shadow-sm backdrop-blur animate-in fade-in',
                        uploading ? 'text-muted-foreground' : 'text-destructive'
                    )}
                    onClick={() => setUploadError(null)}
                >
                    {uploading ? t('herdr.screen.uploading', { name: uploading }) : uploadError}
                </div>
            )}
            {!focused && shown && (
                <button
                    type="button"
                    onClick={() => input.current?.focus({ preventScroll: true })}
                    className="absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full border border-border/70 bg-background/90 px-3 py-1 text-[11.5px] text-muted-foreground shadow-sm backdrop-blur transition-colors hover:text-foreground animate-in fade-in"
                >
                    {t('herdr.screen.clickToType')}
                </button>
            )}
        </div>
    );
}
