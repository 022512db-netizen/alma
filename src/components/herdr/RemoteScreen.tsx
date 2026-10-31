// Another computer's whole screen, to watch and drive: the mouse clicks,
// drags and scrolls there, the keyboard types there, and what is copied
// there lands on this clipboard. A port of the iOS client's ScreenLiveView.

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { ChevronLeft, Loader2, MonitorX } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks/useI18n';
import { readTextFromClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import type { HerdrHost } from '@/lib/herdr/hosts';
import type { AgentsStore } from '@/lib/herdr/agentsStore';
import { useScreenLive, type ScreenLive } from '@/lib/herdr/screenLive';
import { useHostName } from './HostRouteLine';

const DRAG_THRESHOLD = 4;
const MOVE_INTERVAL_MS = 50;

const NAMED_KEYS: Record<string, string> = {
    Enter: 'return',
    Tab: 'tab',
    Backspace: 'delete',
    Delete: 'forwarddelete',
    Escape: 'escape',
    ArrowLeft: 'left',
    ArrowRight: 'right',
    ArrowUp: 'up',
    ArrowDown: 'down',
    Home: 'home',
    End: 'end',
    PageUp: 'pageup',
    PageDown: 'pagedown',
};

const CODE_CHARS: Record<string, string> = {
    Space: 'space',
    Minus: '-',
    Equal: '=',
    BracketLeft: '[',
    BracketRight: ']',
    Backslash: '\\',
    Semicolon: ';',
    Quote: "'",
    Comma: ',',
    Period: '.',
    Slash: '/',
    Backquote: '`',
};

/** The helper's name for a key press that isn't plain typing, like "cmd+shift+left"; null for typing. */
function keyName(e: Pick<KeyboardEvent, 'key' | 'code' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>): string | null {
    const mods = [e.metaKey && 'cmd', e.ctrlKey && 'ctrl', e.altKey && 'opt', e.shiftKey && 'shift'].filter(Boolean) as string[];
    let key: string | null = NAMED_KEYS[e.key] ?? (/^F([1-9]|1[0-5])$/.test(e.key) ? e.key.toLowerCase() : null);
    if (!key) {
        // Typing, unless a modifier other than shift makes it a shortcut.
        if (!e.metaKey && !e.ctrlKey && !e.altKey) return null;
        const m = /^(?:Key([A-Z])|Digit([0-9]))$/.exec(e.code);
        key = m ? (m[1] ?? m[2]).toLowerCase() : (CODE_CHARS[e.code] ?? null);
        if (!key) return null;
    }
    return [...mods, key].join('+');
}

/** Fits a w×h picture inside the box, keeping its shape. */
function fit(box: { w: number; h: number }, w: number, h: number): { w: number; h: number } {
    if (!w || !h || !box.w || !box.h) return { w: 0, h: 0 };
    const scale = Math.min(box.w / w, box.h / h);
    return { w: Math.floor(w * scale), h: Math.floor(h * scale) };
}

const round = (v: number) => Math.round(Math.min(1, Math.max(0, v)) * 10_000) / 10_000;

function useInput(live: ScreenLive | null) {
    const surface = useRef<HTMLDivElement>(null);
    const typing = useRef<HTMLTextAreaElement>(null);
    const drag = useRef<{ x: number; y: number; id: number; dragging: boolean } | null>(null);
    const lastMove = useRef(0);
    const wheel = useRef({ dx: 0, dy: 0, x: 0, y: 0, frame: 0 });

    const at = (e: { clientX: number; clientY: number }) => {
        const r = surface.current!.getBoundingClientRect();
        return { x: round((e.clientX - r.left) / r.width), y: round((e.clientY - r.top) / r.height) };
    };

    useEffect(() => {
        const el = surface.current;
        if (!el || !live) return;
        const w = wheel.current;
        const onWheel = (e: WheelEvent) => {
            e.preventDefault();
            const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? el.clientHeight : 1;
            w.dx -= e.deltaX * unit;
            w.dy -= e.deltaY * unit;
            Object.assign(w, at(e));
            if (w.frame) return;
            w.frame = requestAnimationFrame(() => {
                w.frame = 0;
                const dx = Math.round(w.dx);
                const dy = Math.round(w.dy);
                w.dx -= dx;
                w.dy -= dy;
                if (dx || dy) live.input({ type: 'scroll', x: w.x, y: w.y, dx, dy });
            });
        };
        // Passive listeners can't keep the page from scrolling.
        el.addEventListener('wheel', onWheel, { passive: false });
        return () => {
            el.removeEventListener('wheel', onWheel);
            if (w.frame) cancelAnimationFrame(w.frame);
            w.frame = 0;
        };
    }, [live]);

    const handlers = {
        // The mouse's own default would take focus straight back off the
        // typing field: keep it there.
        onMouseDown: (e: React.MouseEvent) => e.preventDefault(),
        onPointerDown: (e: React.PointerEvent) => {
            e.preventDefault();
            const field = typing.current;
            // An input method draws its candidates at the caret: keep the
            // field where the user last clicked, the spot they type into.
            const box = field?.offsetParent?.getBoundingClientRect();
            if (field && box) {
                field.style.left = `${e.clientX - box.left}px`;
                field.style.top = `${e.clientY - box.top}px`;
            }
            field?.focus({ preventScroll: true });
            if (e.button !== 0) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            drag.current = { x: e.clientX, y: e.clientY, id: e.pointerId, dragging: false };
        },
        onPointerMove: (e: React.PointerEvent) => {
            if (!live) return;
            const d = drag.current;
            if (d && !d.dragging && Math.hypot(e.clientX - d.x, e.clientY - d.y) > DRAG_THRESHOLD) {
                d.dragging = true;
                live.input({ type: 'pointer', action: 'down', ...at({ clientX: d.x, clientY: d.y }) });
            }
            const now = performance.now();
            if (now - lastMove.current < MOVE_INTERVAL_MS) return;
            lastMove.current = now;
            live.input({ type: 'pointer', action: 'move', ...at(e) });
        },
        onPointerUp: (e: React.PointerEvent) => {
            if (!live) return;
            if (e.button === 2 || e.button === 1) {
                live.input({ type: 'pointer', action: e.button === 2 ? 'right' : 'middle', ...at(e) });
                return;
            }
            const d = drag.current;
            drag.current = null;
            if (!d) return;
            if (d.dragging) live.input({ type: 'pointer', action: 'up', ...at(e) });
            else live.input({ type: 'pointer', action: e.detail >= 2 ? 'double' : 'click', ...at(e) });
        },
        onPointerCancel: (e: React.PointerEvent) => {
            const d = drag.current;
            drag.current = null;
            if (d?.dragging && live) live.input({ type: 'pointer', action: 'up', ...at(e) });
        },
        onContextMenu: (e: React.MouseEvent) => e.preventDefault(),
    };

    const typingHandlers = {
        onKeyDown: (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
            // Keys go there, not to Alma's own shortcuts here.
            e.stopPropagation();
            if (!live || e.nativeEvent.isComposing) return;
            const name = keyName(e.nativeEvent);
            if (!name) return;
            e.preventDefault();
            if (name === 'cmd+v') {
                // Paste what is copied here, there.
                void readTextFromClipboard()
                    .then(text => (text ? live.input({ type: 'clipboard', text, paste: true }) : live.input({ type: 'key', key: name })))
                    .catch(() => live.input({ type: 'key', key: name }));
                return;
            }
            live.input({ type: 'key', key: name });
        },
        onInput: (e: React.FormEvent<HTMLTextAreaElement>) => {
            const el = e.currentTarget;
            if ((e.nativeEvent as InputEvent).isComposing) return;
            if (el.value && live) live.input({ type: 'text', text: el.value });
            el.value = '';
        },
        onPaste: (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
            // Edit ▸ Paste: what is copied here, pasted there.
            e.preventDefault();
            const text = e.clipboardData.getData('text/plain');
            if (text && live) live.input({ type: 'clipboard', text, paste: true });
        },
        onCompositionEnd: (e: React.CompositionEvent<HTMLTextAreaElement>) => {
            const el = e.currentTarget;
            if (el.value && live) live.input({ type: 'text', text: el.value });
            el.value = '';
        },
    };

    return { surface, typing, handlers, typingHandlers };
}

export function RemoteScreen({ host, store }: { host: HerdrHost; store: AgentsStore }) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const hostName = useHostName();
    const { live, state } = useScreenLive(store.backend);
    const { surface, typing, handlers, typingHandlers } = useInput(live);
    const [focused, setFocused] = useState(false);

    // Typing goes there as soon as the screen shows, without a click first.
    const ready = state.phase === 'live';
    useEffect(() => {
        if (ready) typing.current?.focus({ preventScroll: true });
    }, [ready, typing]);

    const area = useRef<HTMLDivElement>(null);
    const [box, setBox] = useState({ w: 0, h: 0 });
    useLayoutEffect(() => {
        const el = area.current;
        if (!el) return;
        const measure = () => setBox({ w: el.clientWidth, h: el.clientHeight });
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    const video = useRef<HTMLVideoElement>(null);
    const [videoSize, setVideoSize] = useState({ w: 0, h: 0 });
    useEffect(() => {
        const v = video.current;
        if (!v) return;
        v.srcObject = state.stream;
        if (state.stream) void v.play().catch(() => {});
    }, [state.stream]);

    const [stillSize, setStillSize] = useState({ w: 0, h: 0 });
    const showVideo = state.video && !!state.stream;
    const shape = showVideo && videoSize.w ? videoSize : state.width ? { w: state.width, h: state.height } : stillSize;
    const size = fit(box, shape.w, shape.h);
    const hasPicture = showVideo || !!state.still;

    const status =
        state.phase === 'live'
            ? showVideo
                ? t('herdr.remoteScreen.video')
                : t('herdr.remoteScreen.stills')
            : state.phase === 'connecting'
              ? t('herdr.empty.connecting')
              : null;

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex h-12 shrink-0 items-center gap-2 pr-[18px] pl-[14px]">
                <Button size="icon-sm" variant="ghost" className="text-muted-foreground" aria-label={t('common.back')} onClick={() => navigate(-1)}>
                    <ChevronLeft className="size-4" />
                </Button>
                <span className="flex min-w-0 items-center gap-2 text-[13px] leading-5">
                    <span className="shrink-0 text-muted-foreground">{hostName(host)}</span>
                    <span className="shrink-0 text-[12px] text-muted-foreground/50">/</span>
                    <span className="truncate font-medium">{t('herdr.remoteScreen.title')}</span>
                </span>
                <span className="flex-1" />
                {state.phase === 'live' && (
                    <span className="text-[12px] text-muted-foreground/70">
                        {focused ? t('herdr.remoteScreen.typing') : t('herdr.remoteScreen.clickToControl')}
                    </span>
                )}
                {status && (
                    <span className="flex items-center gap-1.5 text-[12px] text-muted-foreground">
                        <span className={cn('size-[6px] rounded-full', state.phase === 'live' ? 'bg-foreground/50' : 'bg-foreground/20')} />
                        {status}
                    </span>
                )}
            </div>
            <div ref={area} className="relative mx-[18px] mb-[18px] flex min-h-0 flex-1 items-center justify-center">
                {state.phase === 'unbound' || (state.phase === 'error' && !hasPicture) ? (
                    <div className="flex max-w-[360px] flex-col items-center gap-2 text-center">
                        <MonitorX className="size-6 text-muted-foreground/70" strokeWidth={1.5} />
                        <div className="text-[14px] font-medium">{t('herdr.remoteScreen.unavailable', { name: hostName(host) })}</div>
                        <div className="text-[12.5px] text-muted-foreground">{state.error ?? t('herdr.remoteScreen.unavailableDetail')}</div>
                    </div>
                ) : !hasPicture ? (
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                ) : null}
                <div
                    ref={surface}
                    {...handlers}
                    style={{ width: size.w, height: size.h }}
                    className={cn(
                        'absolute touch-none overflow-hidden rounded-[6px] bg-black select-none',
                        'shadow-[0_0_0_0.5px_var(--border),0_10px_30px_-12px_rgba(0,0,0,0.25)]',
                        !hasPicture && 'invisible',
                        focused && 'shadow-[0_0_0_1px_color-mix(in_oklab,var(--foreground)_35%,transparent),0_10px_30px_-12px_rgba(0,0,0,0.25)]'
                    )}
                >
                    <video
                        ref={video}
                        muted
                        playsInline
                        className={cn('pointer-events-none size-full', !showVideo && 'hidden')}
                        onLoadedMetadata={e => setVideoSize({ w: e.currentTarget.videoWidth, h: e.currentTarget.videoHeight })}
                        onResize={e => setVideoSize({ w: e.currentTarget.videoWidth, h: e.currentTarget.videoHeight })}
                        onPlaying={() => live?.videoPlaying()}
                    />
                    {!showVideo && state.still && (
                        <img
                            src={state.still}
                            alt=""
                            draggable={false}
                            className="pointer-events-none size-full"
                            onLoad={e => !state.width && setStillSize({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
                        />
                    )}
                </div>
                {/* Where the keyboard goes while the screen has focus; a textarea so input methods work. */}
                <textarea
                    ref={typing}
                    {...typingHandlers}
                    aria-label={t('herdr.remoteScreen.title')}
                    autoCapitalize="off"
                    autoCorrect="off"
                    spellCheck={false}
                    onFocus={() => setFocused(true)}
                    onBlur={() => setFocused(false)}
                    className="pointer-events-none absolute top-1/2 left-1/2 size-px resize-none overflow-hidden opacity-0"
                />
            </div>
        </div>
    );
}
