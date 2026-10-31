// What a pane shows, live while on screen: for shells, for agents without a
// transcript, and for a look at what the chat can't say. A port of the iOS
// client's AgentScreen.

import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeftRight, Command, CornerDownLeft, Minus, Plus, Shrink, WrapText } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import type { AgentsStore } from '@/lib/herdr/agentsStore';
import { findPane, type HerdrPane } from '@/lib/herdr/models';
import { ansiLines, fittingRules, reflow, spanColors, stripAnsi, textWidth, trimTrailingBlankLines } from '@/lib/herdr/terminal';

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
    /** The widest line, in cells. */
    widest: number;
}

const EMPTY: ScreenState = { text: '', cols: null, rows: null, widest: 0 };

/**
 * The pane's screen, pushed over /ws/herdr/screen. An Alma that doesn't know
 * the socket leaves it silent, so a watchdog gives up after 6s and the feed
 * polls instead, trying the socket again every 30s.
 */
export function useScreenFeed(store: AgentsStore, paneID: string): ScreenState {
    const [state, setState] = useState<ScreenState>(EMPTY);

    useEffect(() => {
        const abort = new AbortController();
        const signal = abort.signal;
        setState(EMPTY);

        const apply = (patch: { raw?: string; cols?: number | null; rows?: number | null }) =>
            setState(prev => {
                let next = prev;
                if (typeof patch.cols === 'number' && patch.cols !== prev.cols) next = { ...next, cols: patch.cols };
                if (typeof patch.rows === 'number' && patch.rows !== prev.rows) next = { ...next, rows: patch.rows };
                if (patch.raw !== undefined) {
                    const text = trimTrailingBlankLines(patch.raw);
                    if (text !== prev.text) {
                        const widest = stripAnsi(text)
                            .split('\n')
                            .reduce((w, l) => Math.max(w, textWidth(l)), 0);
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
                const res = await store.rpc('pane.read', { pane_id: paneID, source: 'visible', format: 'ansi' });
                if (typeof res?.read?.text === 'string') apply({ raw: res.read.text });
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
                const end = (how: 'gone' | 'dropped' | 'unsupported') => {
                    clearTimeout(watchdog);
                    signal.removeEventListener('abort', onAbort);
                    ws.onmessage = ws.onclose = ws.onerror = null;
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
                        apply({ cols: j.cols, rows: j.rows, raw: j.read?.text ?? '' });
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
                await sleep(working ? 700 : 1400, signal);
            }
        })();
        return () => abort.abort();
    }, [store, paneID]);

    return state;
}

/** ANSI text drawn in the terminal face, one row per line. */
export const TerminalText = memo(function TerminalText({ raw, fontSize = 12, className }: { raw: string; fontSize?: number; className?: string }) {
    const lines = useMemo(() => ansiLines(raw), [raw]);
    return (
        <div className={cn('select-text whitespace-pre font-mono leading-[1.25]', className)} style={{ fontSize }}>
            {lines.map((spans, i) => (
                <div key={i} className="min-h-[1.25em]">
                    {spans.map((s, k) => {
                        const c = spanColors(s.style);
                        return (
                            <span
                                key={k}
                                style={{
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
const SIZE_KEY = 'alma.herdr.screen.fontSize';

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

export function ScreenView({ store, pane, autoFocus }: { store: AgentsStore; pane: HerdrPane; autoFocus?: boolean }) {
    const { t } = useI18n();
    const feed = useScreenFeed(store, pane.id);
    const [mode, setMode] = useState<WidthMode>(() => stored(MODE_KEY, 'reflow', v => v === 'reflow' || v === 'original' || v === 'fit'));
    const [fontSize, setFontSize] = useState<number>(() => stored(SIZE_KEY, 12, v => typeof v === 'number' && v >= 8 && v <= 22));
    const [showKeys, setShowKeys] = useState(false);
    const [line, setLine] = useState('');
    const [viewport, setViewport] = useState(0);
    const scroller = useRef<HTMLDivElement>(null);
    const input = useRef<HTMLInputElement>(null);
    const probe = useRef<HTMLSpanElement>(null);
    /** One cell's width per point of font size. */
    const [cell, setCell] = useState(0.6);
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

    useLayoutEffect(() => {
        const w = probe.current?.getBoundingClientRect().width;
        if (w) setCell(w / 10 / fontSize);
    }, [fontSize]);

    useEffect(() => {
        const el = scroller.current;
        if (!el) return;
        const ro = new ResizeObserver(() => setViewport(el.clientWidth - 32));
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    useEffect(() => {
        if (autoFocus) input.current?.focus();
    }, [autoFocus, pane.id]);

    const columns = feed.cols ?? Math.max(feed.widest, 80);
    const fitSize = viewport > 0 ? Math.min(22, Math.max(5, viewport / (columns * cell))) : fontSize;
    const shownSize = mode === 'fit' ? fitSize : fontSize;
    const windowColumns = viewport > 0 ? Math.floor(viewport / (fontSize * cell)) : columns;

    const shown = history ?? feed.text;

    const raw = useMemo(() => {
        if (!shown) return '';
        if (mode === 'reflow' && windowColumns < columns) return reflow(shown, columns, windowColumns);
        return fittingRules(shown, columns);
    }, [shown, mode, columns, windowColumns]);

    // Follow the bottom, as a terminal does, unless the user scrolled up.
    const pinned = useRef(true);
    useLayoutEffect(() => {
        const el = scroller.current;
        if (!el) return;
        if (keepFromBottom.current !== null) {
            // History went in above: keep what the user was looking at in place.
            el.scrollTop = el.scrollHeight - keepFromBottom.current;
            keepFromBottom.current = null;
        } else if (pinned.current) el.scrollTop = el.scrollHeight;
    }, [raw, shownSize]);

    const setSize = (s: number) => {
        const v = Math.min(22, Math.max(8, Math.round(s)));
        setFontSize(v);
        store_(SIZE_KEY, v);
    };
    const pickMode = (m: WidthMode) => {
        setMode(m);
        store_(MODE_KEY, m);
    };

    const send = () => {
        const typed = line;
        setLine('');
        setHistory(null);
        pinned.current = true;
        void (async () => {
            try {
                if (typed) await store.sendText(pane, typed);
                await store.sendKeys(pane, ['enter']);
            } catch {
                /* the screen shows what landed */
            }
        })();
    };

    const MODES: { mode: WidthMode; icon: typeof WrapText; label: string }[] = [
        { mode: 'reflow', icon: WrapText, label: t('herdr.screen.reflow') },
        { mode: 'original', icon: ArrowLeftRight, label: t('herdr.screen.original') },
        { mode: 'fit', icon: Shrink, label: t('herdr.screen.fit') },
    ];
    const ModeIcon = MODES.find(m => m.mode === mode)!.icon;

    return (
        <div className="relative flex min-h-0 flex-1 flex-col">
            <span ref={probe} aria-hidden className="pointer-events-none invisible absolute whitespace-pre font-mono" style={{ fontSize }}>
                0000000000
            </span>
            <div
                ref={scroller}
                onScroll={e => {
                    const el = e.currentTarget;
                    pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
                    if (el.scrollTop <= 0) loadHistory();
                }}
                onWheel={e => {
                    const el = e.currentTarget;
                    // A screen that fits never scrolls, so ask on the wheel too.
                    if (e.deltaY < 0 && el.scrollTop <= 0) loadHistory();
                    // Scrolling on past the end goes back to the live screen.
                    else if (e.deltaY > 0 && history !== null && el.scrollHeight - el.scrollTop - el.clientHeight < 2) setHistory(null);
                }}
                className={cn('min-h-0 flex-1 overflow-y-auto px-4 pt-3 pb-4', mode === 'original' ? 'overflow-x-auto' : 'overflow-x-hidden')}
            >
                {shown ? (
                    <TerminalText raw={raw} fontSize={shownSize} />
                ) : (
                    <div className="pt-10 text-center text-[12.5px] text-muted-foreground">{t('herdr.screen.loading')}</div>
                )}
            </div>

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

            <div className="flex flex-col gap-2 px-4 pb-3">
                {showKeys && <KeyStrip send={keys => void store.sendKeys(pane, keys).catch(() => {})} />}
                <div className="flex items-center gap-2">
                    <KeysToggle on={showKeys} onToggle={() => setShowKeys(s => !s)} />
                    <input
                        ref={input}
                        value={line}
                        onChange={e => setLine(e.target.value)}
                        onKeyDown={e => {
                            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                e.preventDefault();
                                send();
                            }
                        }}
                        spellCheck={false}
                        autoCapitalize="off"
                        autoCorrect="off"
                        placeholder={t('herdr.screen.typeCommand')}
                        className="h-9 min-w-0 flex-1 rounded-[18px] border border-border/70 bg-background px-3.5 font-mono text-[13px] outline-none placeholder:text-muted-foreground/70 focus:border-ring"
                    />
                    <Button type="button" size="icon" className="shrink-0 rounded-full" onClick={send} aria-label={t('herdr.screen.send')}>
                        <CornerDownLeft className="size-4" />
                    </Button>
                </div>
            </div>
        </div>
    );
}
