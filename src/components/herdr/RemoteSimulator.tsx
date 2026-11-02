// An iOS simulator on another Mac, as if it ran here: docked beside the
// agent chat or popped out into a window shaped like the device. The mouse
// is the finger (click taps, drag swipes, a trackpad scroll swipes a list),
// and while it has focus the keyboard is the simulator's hardware keyboard.
// The desktop counterpart of the iOS app's SimulatorFullView.

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
    ArrowLeft,
    Camera,
    Check,
    Circle,
    Ellipsis,
    LayoutGrid,
    Loader2,
    Lock,
    PanelRightClose,
    Pin,
    PictureInPicture2,
    RotateCcw,
    Smartphone,
    Vibrate,
    Volume1,
    Volume2,
    X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks/useI18n';
import { readTextFromClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import type { HerdrBackend } from '@/lib/herdr/backend';
import {
    isAndroidSimulator,
    keyUsage,
    screenRadius,
    simulatorDock,
    useDockedSimulator,
    useSimulatorLive,
    useSimulators,
    type DockedSimulator,
    type SimulatorDevice,
    type SimulatorLive,
    type SimulatorLiveState,
} from '@/lib/herdr/simulatorLive';

const MOVE_INTERVAL_MS = 1000 / 60;
/** A trackpad scroll this long without a new event lifts the finger. */
const WHEEL_IDLE_MS = 120;

// HID keyboard page usages.
const MOD_CTRL = 224;
const MOD_SHIFT = 225;
const MOD_ALT = 226;
const MOD_GUI = 227;

function modsOf(e: Pick<KeyboardEvent, 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>): number[] {
    return [e.ctrlKey && MOD_CTRL, e.shiftKey && MOD_SHIFT, e.altKey && MOD_ALT, e.metaKey && MOD_GUI].filter((m): m is number => typeof m === 'number');
}

function fit(box: { w: number; h: number }, w: number, h: number): { w: number; h: number } {
    if (!w || !h || !box.w || !box.h) return { w: 0, h: 0 };
    const scale = Math.min(box.w / w, box.h / h);
    return { w: Math.floor(w * scale), h: Math.floor(h * scale) };
}

const clamp = (v: number) => Math.min(1, Math.max(0, v));
const round = (v: number) => Math.round(clamp(v) * 10_000) / 10_000;

const isMac = typeof navigator !== 'undefined' && /Mac/.test(navigator.userAgent);

/** The picture as a PNG data URL: the video's current frame, or the still. */
async function snapshot(video: HTMLVideoElement | null, still: string | null): Promise<string | null> {
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    if (video && video.videoWidth) {
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        ctx.drawImage(video, 0, 0);
        return canvas.toDataURL('image/png');
    }
    if (!still) return null;
    const img = new Image();
    img.src = still;
    await img.decode();
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    ctx.drawImage(img, 0, 0);
    return canvas.toDataURL('image/png');
}

type SimulatorAction = 'home' | 'back' | 'switcher' | 'screenshot' | 'rotateLeft' | 'rotateRight' | 'shake' | 'lock' | 'volumeUp' | 'volumeDown';

function useFingerInput(live: SimulatorLive | null, onShortcut: (name: SimulatorAction) => void, android: boolean) {
    const surface = useRef<HTMLDivElement>(null);
    const typing = useRef<HTMLTextAreaElement>(null);
    const down = useRef<number | null>(null);
    const lastMove = useRef(0);
    const [cursor, setCursor] = useState<{ x: number; y: number; pair: boolean } | null>(null);

    const at = (e: { clientX: number; clientY: number }) => {
        const r = surface.current!.getBoundingClientRect();
        return { x: round((e.clientX - r.left) / r.width), y: round((e.clientY - r.top) / r.height) };
    };
    // ⌥ puts a second finger down mirrored across the screen's centre, as in
    // Simulator.app: dragging toward or away from the centre pinches.
    const fingers = (e: { clientX: number; clientY: number; altKey: boolean }) => {
        const p = at(e);
        return e.altKey ? { ...p, x2: round(1 - p.x), y2: round(1 - p.y) } : p;
    };

    // A trackpad scroll is a finger dragged across the screen: down where the
    // pointer is, moved by the scroll, up once it stops.
    useEffect(() => {
        const el = surface.current;
        if (!el || !live) return;
        let finger: { x0: number; y0: number; x: number; y: number } | null = null;
        // A trackpad pinch (a wheel with ctrlKey): two fingers either side of the pointer.
        let pair: { x: number; y: number; d: number } | null = null;
        let idle: ReturnType<typeof setTimeout> | null = null;
        const pairAt = (phase: 'down' | 'move' | 'up', p: { x: number; y: number; d: number }) =>
            live.input({
                type: 'touch',
                phase,
                x: round(p.x - p.d),
                y: round(p.y - p.d),
                x2: round(p.x + p.d),
                y2: round(p.y + p.d),
            });
        const lift = () => {
            if (finger) live.input({ type: 'touch', phase: 'up', x: round(finger.x), y: round(finger.y) });
            if (pair) pairAt('up', pair);
            finger = null;
            pair = null;
        };
        const onWheel = (e: WheelEvent) => {
            e.preventDefault();
            if (down.current !== null) return;
            const r = el.getBoundingClientRect();
            if (e.ctrlKey || pair) {
                if (finger) lift();
                if (!pair) {
                    const p = at(e);
                    pair = { x: p.x, y: p.y, d: 0.08 };
                    pairAt('down', pair);
                }
                pair.d = Math.min(0.45, Math.max(0.02, pair.d * Math.exp(-e.deltaY / 100)));
                const now = performance.now();
                if (now - lastMove.current >= MOVE_INTERVAL_MS) {
                    lastMove.current = now;
                    pairAt('move', pair);
                }
                if (idle) clearTimeout(idle);
                idle = setTimeout(lift, WHEEL_IDLE_MS);
                return;
            }
            const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? r.height : 1;
            if (!finger) {
                const p = at(e);
                finger = { x0: p.x, y0: p.y, x: p.x, y: p.y };
                live.input({ type: 'touch', phase: 'down', x: p.x, y: p.y });
            }
            finger.x -= (e.deltaX * unit) / r.width;
            finger.y -= (e.deltaY * unit) / r.height;
            // Off the edge: lift and start over where the scroll began, as a thumb does.
            if (finger.x < 0.02 || finger.x > 0.98 || finger.y < 0.02 || finger.y > 0.98) {
                const { x0, y0 } = finger;
                finger.x = clamp(finger.x);
                finger.y = clamp(finger.y);
                lift();
                finger = { x0, y0, x: x0, y: y0 };
                live.input({ type: 'touch', phase: 'down', x: x0, y: y0 });
            } else {
                const now = performance.now();
                if (now - lastMove.current >= MOVE_INTERVAL_MS) {
                    lastMove.current = now;
                    live.input({ type: 'touch', phase: 'move', x: round(finger.x), y: round(finger.y) });
                }
            }
            if (idle) clearTimeout(idle);
            idle = setTimeout(lift, WHEEL_IDLE_MS);
        };
        el.addEventListener('wheel', onWheel, { passive: false });
        return () => {
            el.removeEventListener('wheel', onWheel);
            if (idle) clearTimeout(idle);
            lift();
        };
    }, [live]);

    const handlers = {
        onMouseDown: (e: React.MouseEvent) => e.preventDefault(),
        onPointerDown: (e: React.PointerEvent) => {
            e.preventDefault();
            typing.current?.focus({ preventScroll: true });
            if (e.button !== 0 || !live) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            down.current = e.pointerId;
            live.input({ type: 'touch', phase: 'down', ...fingers(e) });
        },
        onPointerMove: (e: React.PointerEvent) => {
            const r = surface.current!.getBoundingClientRect();
            setCursor({ x: e.clientX - r.left, y: e.clientY - r.top, pair: e.altKey });
            if (down.current !== e.pointerId || !live) return;
            const now = performance.now();
            if (now - lastMove.current < MOVE_INTERVAL_MS) return;
            lastMove.current = now;
            live.input({ type: 'touch', phase: 'move', ...fingers(e) });
        },
        onPointerUp: (e: React.PointerEvent) => {
            if (down.current !== e.pointerId) return;
            down.current = null;
            live?.input({ type: 'touch', phase: 'up', ...fingers(e) });
        },
        onPointerCancel: (e: React.PointerEvent) => {
            if (down.current !== e.pointerId) return;
            down.current = null;
            live?.input({ type: 'touch', phase: 'up', ...fingers(e) });
        },
        onPointerLeave: () => setCursor(null),
        onContextMenu: (e: React.MouseEvent) => e.preventDefault(),
    };

    const typingHandlers = {
        onKeyDown: (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
            // Keys go to the simulator, not to Alma's own shortcuts here.
            e.stopPropagation();
            const n = e.nativeEvent;
            // An input method is composing: what it commits arrives as input.
            if (!live || n.isComposing || n.key === 'Process' || n.keyCode === 229) return;
            if (n.metaKey && n.shiftKey && n.code === 'KeyH') {
                e.preventDefault();
                onShortcut('home');
                return;
            }
            if (n.metaKey && !n.shiftKey && n.code === 'KeyS') {
                e.preventDefault();
                onShortcut('screenshot');
                return;
            }
            // Simulator.app's: ⌘← ⌘→ turn the device, ⌃⌘Z shakes it, ⌘L locks it.
            if (n.metaKey && !n.shiftKey && !n.altKey && (n.code === 'ArrowLeft' || n.code === 'ArrowRight')) {
                e.preventDefault();
                onShortcut(n.code === 'ArrowLeft' ? 'rotateLeft' : 'rotateRight');
                return;
            }
            // Android Studio's: ⌘⌫ goes back, ⌘O opens Recents.
            if (android && n.metaKey && !n.shiftKey && !n.ctrlKey && !n.altKey && (n.code === 'Backspace' || n.code === 'KeyO')) {
                e.preventDefault();
                onShortcut(n.code === 'Backspace' ? 'back' : 'switcher');
                return;
            }
            if (!android && n.metaKey && n.ctrlKey && n.code === 'KeyZ') {
                e.preventDefault();
                onShortcut('shake');
                return;
            }
            if (n.metaKey && !n.ctrlKey && !n.shiftKey && !n.altKey && n.code === 'KeyL') {
                e.preventDefault();
                onShortcut('lock');
                return;
            }
            if (n.metaKey && n.ctrlKey && (n.code === 'ArrowUp' || n.code === 'ArrowDown')) {
                e.preventDefault();
                onShortcut(n.code === 'ArrowUp' ? 'volumeUp' : 'volumeDown');
                return;
            }
            if (n.metaKey && !n.shiftKey && n.code === 'KeyV') {
                // What is copied here, pasted there.
                e.preventDefault();
                void readTextFromClipboard()
                    .then(text => text && live.input({ type: 'text', text }))
                    .catch(() => {});
                return;
            }
            const usage = keyUsage(n.code);
            if (usage === null) return;
            // Plain typing goes as keys too, so the simulator's own keyboard
            // layout and shortcuts behave as on a hardware keyboard.
            e.preventDefault();
            live.input({ type: 'key', usage, mods: modsOf(n) });
        },
        onInput: (e: React.FormEvent<HTMLTextAreaElement>) => {
            const el = e.currentTarget;
            if ((e.nativeEvent as InputEvent).isComposing) return;
            if (el.value && live) live.input({ type: 'text', text: el.value });
            el.value = '';
        },
        onPaste: (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
            e.preventDefault();
            const text = e.clipboardData.getData('text/plain');
            if (text && live) live.input({ type: 'text', text });
        },
        onCompositionEnd: (e: React.CompositionEvent<HTMLTextAreaElement>) => {
            const el = e.currentTarget;
            if (el.value && live) live.input({ type: 'text', text: el.value });
            el.value = '';
        },
    };

    return { surface, typing, handlers, typingHandlers, cursor };
}

/** The simulator's screen, fitted into whatever box it is given. */
function SimulatorScreen({
    live,
    state,
    hostName,
    autoFocus,
    onShortcut,
    videoRef,
    className,
    android = false,
}: {
    live: SimulatorLive | null;
    state: SimulatorLiveState;
    hostName: string;
    autoFocus: boolean;
    android?: boolean;
    onShortcut: (name: SimulatorAction) => void;
    videoRef: React.RefObject<HTMLVideoElement>;
    className?: string;
}) {
    const { t } = useI18n();
    const { surface, typing, handlers, typingHandlers, cursor } = useFingerInput(live, onShortcut, android);
    const [focused, setFocused] = useState(false);

    const ready = state.phase === 'live';
    useEffect(() => {
        if (ready && autoFocus) typing.current?.focus({ preventScroll: true });
    }, [ready, autoFocus, typing]);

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

    useEffect(() => {
        const v = videoRef.current;
        if (!v) return;
        v.srcObject = state.stream;
        if (state.stream) void v.play().catch(() => {});
    }, [state.stream, videoRef]);

    const [stillSize, setStillSize] = useState({ w: 0, h: 0 });
    const showVideo = state.video && !!state.stream;
    const shape = state.width ? { w: state.width, h: state.height } : stillSize;
    const size = fit(box, shape.w, shape.h);
    const hasPicture = showVideo || !!state.still;
    const radius = screenRadius(size.w, size.h);

    const placeholder =
        state.phase === 'gone'
            ? t('herdr.simulator.gone')
            : state.phase === 'error' && !hasPicture
              ? (state.error ?? t('herdr.simulator.failed', { name: hostName }))
              : state.phase === 'booting'
                ? t('herdr.simulator.booting')
                : null;

    return (
        <div ref={area} className={cn('relative flex min-h-0 flex-1 items-center justify-center', className)}>
            {!hasPicture &&
                (placeholder ? (
                    <div className="flex max-w-[260px] flex-col items-center gap-2 text-center text-[12.5px] text-muted-foreground">
                        {state.phase === 'booting' ? (
                            <Loader2 className="size-5 animate-spin" />
                        ) : (
                            <Smartphone className="size-6 opacity-70" strokeWidth={1.5} />
                        )}
                        {placeholder}
                    </div>
                ) : (
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                ))}
            <div
                ref={surface}
                {...handlers}
                style={{ width: size.w, height: size.h, borderRadius: radius }}
                className={cn(
                    'absolute cursor-none touch-none overflow-hidden bg-black select-none [-webkit-app-region:no-drag]',
                    'shadow-[0_0_0_0.5px_var(--border),0_10px_30px_-12px_rgba(0,0,0,0.3)]',
                    !hasPicture && 'invisible',
                    focused && 'shadow-[0_0_0_1px_color-mix(in_oklab,var(--foreground)_30%,transparent),0_10px_30px_-12px_rgba(0,0,0,0.3)]'
                )}
            >
                <video
                    ref={videoRef}
                    muted
                    playsInline
                    className={cn('pointer-events-none size-full', !showVideo && 'hidden')}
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
                {/* The finger: a faint dot where it would land, and its mirror while ⌥ is held. */}
                {cursor &&
                    [cursor, ...(cursor.pair ? [{ x: size.w - cursor.x, y: size.h - cursor.y }] : [])].map((c, i) => (
                        <span
                            key={i}
                            className="pointer-events-none absolute size-[22px] -translate-x-1/2 -translate-y-1/2 rounded-full border border-white/50 bg-white/25 shadow-[0_0_0_0.5px_rgba(0,0,0,0.25)]"
                            style={{ left: c.x, top: c.y }}
                        />
                    ))}
            </div>
            {/* The keyboard's target while the simulator has focus; a textarea so input methods work. */}
            <textarea
                ref={typing}
                {...typingHandlers}
                aria-label={t('herdr.simulator.title')}
                autoCapitalize="off"
                autoCorrect="off"
                spellCheck={false}
                onFocus={() => setFocused(true)}
                onBlur={() => setFocused(false)}
                className="pointer-events-none absolute top-1/2 left-1/2 size-px resize-none overflow-hidden opacity-0"
            />
        </div>
    );
}

/** ⌂, ⌘S, turning, shaking and the side buttons: the same from the header and from the keyboard. */
function useSimulatorActions(live: SimulatorLive | null, name: string, popped = false) {
    const { t } = useI18n();
    const video = useRef<HTMLVideoElement>(null);
    const stillRef = useRef<string | null>(null);
    const act = (what: SimulatorAction) => {
        if (what === 'home' || what === 'back' || what === 'switcher') {
            live?.input({ type: 'button', name: what });
            return;
        }
        if (what === 'rotateLeft' || what === 'rotateRight') {
            live?.input({ type: 'rotate', dir: what === 'rotateLeft' ? 'left' : 'right' });
            return;
        }
        if (what === 'shake') {
            live?.input({ type: 'shake' });
            return;
        }
        if (what === 'lock' || what === 'volumeUp' || what === 'volumeDown') {
            live?.input({ type: 'button', name: what });
            return;
        }
        void (async () => {
            const png = await snapshot(video.current?.videoWidth ? video.current : null, stillRef.current).catch(() => null);
            if (!png) return;
            const file = await window.almaSimulator?.saveScreenshot(png, name);
            if (file)
                toast.success(t('herdr.simulator.saved'), {
                    description: file.split(/[/\\]/).pop(),
                    // A popped-out window is all title bar at the top.
                    position: popped ? 'bottom-center' : undefined,
                });
        })();
    };
    return { video, stillRef, act };
}

/**
 * The device's side buttons and its shake (Recents on Android), which a bar
 * has no room for. Like the bar's buttons it never takes the keyboard from
 * the simulator, and the volume stays open to be pressed again.
 */
function HardwareMenu({ act, triggerClassName, android = false }: { act: (what: SimulatorAction) => void; triggerClassName: string; android?: boolean }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const items: { what: SimulatorAction; icon: typeof Lock; label: string; keys: string; stay?: boolean }[] = [
        ...(android ? [{ what: 'switcher' as const, icon: LayoutGrid, label: t('herdr.simulator.recents'), keys: '⌘O' }] : []),
        { what: 'lock', icon: Lock, label: t(android ? 'herdr.simulator.power' : 'herdr.simulator.lock'), keys: '⌘L' },
        { what: 'volumeUp', icon: Volume2, label: t('herdr.simulator.volumeUp'), keys: '⌃⌘↑', stay: true },
        { what: 'volumeDown', icon: Volume1, label: t('herdr.simulator.volumeDown'), keys: '⌃⌘↓', stay: true },
        ...(android ? [] : [{ what: 'shake' as const, icon: Vibrate, label: t('herdr.simulator.shake'), keys: '⌃⌘Z' }]),
    ];
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button size="icon-xs" variant="ghost" className={triggerClassName} title={t('herdr.simulator.hardware')}>
                    <Ellipsis className="size-3.5" />
                </Button>
            </PopoverTrigger>
            <PopoverContent
                align="end"
                className="w-52 p-1"
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
                onMouseDown={e => e.preventDefault()}
            >
                {items.map(({ what, icon: Icon, label, keys, stay }) => (
                    <button
                        key={what}
                        type="button"
                        onClick={() => {
                            act(what);
                            if (!stay) setOpen(false);
                        }}
                        className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] hover:bg-muted"
                    >
                        <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                        <span className="flex-1 truncate text-left">{label}</span>
                        <span className="shrink-0 text-[11px] text-muted-foreground">{keys}</span>
                    </button>
                ))}
            </PopoverContent>
        </Popover>
    );
}

export function SimulatorPicker({
    backend,
    current,
    onPick,
    children,
    align = 'end',
}: {
    backend: HerdrBackend;
    current?: string;
    onPick: (d: SimulatorDevice) => void;
    children: React.ReactNode;
    align?: 'start' | 'end';
}) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const { data, error, isLoading } = useSimulators(open ? backend : null);
    const families: string[] = ['iPhone', 'iPad', 'Android', 'other'];
    const groups = families
        .map(f => [f, (data ?? []).filter(d => (families.includes(d.family) ? d.family : 'other') === f)] as const)
        .filter(([, list]) => list.length > 0);
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>{children}</PopoverTrigger>
            <PopoverContent align={align} className="max-h-[420px] w-64 overflow-y-auto p-1">
                {isLoading ? (
                    <div className="flex justify-center py-4">
                        <Loader2 className="size-4 animate-spin text-muted-foreground" />
                    </div>
                ) : error || !data?.length ? (
                    <div className="px-3 py-3 text-[12.5px] text-muted-foreground">{t('herdr.simulator.none')}</div>
                ) : (
                    groups.map(([family, list]) => (
                        <div key={family} className="pb-1">
                            <div className="px-2 pt-1.5 pb-1 text-[11px] font-medium text-muted-foreground">
                                {family === 'other' ? t('herdr.simulator.other') : family}
                            </div>
                            {list.map(d => (
                                <button
                                    key={d.udid}
                                    type="button"
                                    onClick={() => {
                                        setOpen(false);
                                        onPick(d);
                                    }}
                                    className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] hover:bg-muted"
                                >
                                    <span className="flex-1 truncate text-left">{d.name}</span>
                                    <span className="shrink-0 text-[11px] text-muted-foreground">{d.runtime.replace(/^(iOS|Android)\s*/, '')}</span>
                                    {d.udid === current ? (
                                        <Check className="size-3.5 shrink-0" />
                                    ) : d.state === 'Booted' ? (
                                        <Circle className="size-2 shrink-0 fill-green-500 text-green-500" aria-label={t('herdr.simulator.running')} />
                                    ) : (
                                        <span className="size-3.5 shrink-0" />
                                    )}
                                </button>
                            ))}
                        </div>
                    ))
                )}
            </PopoverContent>
        </Popover>
    );
}

const DOCK_MIN = 220;
const DOCK_MAX = 760;

/** Beside the agent chat, as wide as the user drags it. */
export function SimulatorDock({ backend, hostName, target }: { backend: HerdrBackend; hostName: string; target: DockedSimulator }) {
    const { t } = useI18n();
    const { live, state } = useSimulatorLive(backend, target.udid);
    const name = state.name ?? target.name ?? t('herdr.simulator.title');
    const { video, stillRef, act } = useSimulatorActions(live, name);
    stillRef.current = state.still;
    const android = isAndroidSimulator(target.udid);
    const [width, setWidth] = useState(() => simulatorDock.width());

    const startResize = (e: React.PointerEvent) => {
        e.preventDefault();
        const x0 = e.clientX;
        const w0 = width;
        let w = w0;
        const move = (ev: PointerEvent) => {
            w = Math.min(DOCK_MAX, Math.max(DOCK_MIN, w0 + x0 - ev.clientX));
            setWidth(w);
        };
        const up = () => {
            window.removeEventListener('pointermove', move);
            window.removeEventListener('pointerup', up);
            simulatorDock.setWidth(w);
        };
        window.addEventListener('pointermove', move);
        window.addEventListener('pointerup', up);
    };

    return (
        <div className="relative flex h-full shrink-0 flex-col border-l border-border/60" style={{ width }}>
            <div
                role="separator"
                aria-orientation="vertical"
                onPointerDown={startResize}
                className="absolute inset-y-0 -left-[3px] z-10 w-[6px] cursor-col-resize hover:bg-foreground/10"
            />
            {/* Its buttons never take the keyboard: keys stay with the simulator. */}
            <div className="flex h-12 shrink-0 items-center gap-1 pr-2.5 pl-3" onMouseDown={e => e.preventDefault()}>
                <SimulatorPicker
                    backend={backend}
                    current={target.udid}
                    align="start"
                    onPick={d => simulatorDock.set({ host: backend.hostId, udid: d.udid, name: d.name })}
                >
                    <button type="button" className="-ml-1 min-w-0 rounded-md px-1.5 py-1 text-left text-[13px] leading-5 hover:bg-foreground/[0.04]">
                        <span className="block truncate font-medium">{name}</span>
                    </button>
                </SimulatorPicker>
                <span className="min-w-0 shrink truncate text-[12px] text-muted-foreground">{hostName}</span>
                <span className="flex-1" />
                {android && (
                    <Button size="icon-xs" variant="ghost" className="text-muted-foreground" title={t('herdr.simulator.back')} onClick={() => act('back')}>
                        <ArrowLeft className="size-3.5" />
                    </Button>
                )}
                <Button
                    size="icon-xs"
                    variant="ghost"
                    className="text-muted-foreground"
                    title={t(android ? 'herdr.simulator.homeAndroid' : 'herdr.simulator.home')}
                    onClick={() => act('home')}
                >
                    <Circle className="size-3.5" />
                </Button>
                <Button
                    size="icon-xs"
                    variant="ghost"
                    className="text-muted-foreground"
                    title={t('herdr.simulator.screenshot')}
                    onClick={() => act('screenshot')}
                >
                    <Camera className="size-3.5" />
                </Button>
                <Button size="icon-xs" variant="ghost" className="text-muted-foreground" title={t('herdr.simulator.rotate')} onClick={() => act('rotateLeft')}>
                    <RotateCcw className="size-3.5" />
                </Button>
                <HardwareMenu act={act} android={android} triggerClassName="text-muted-foreground" />
                {window.almaSimulator && (
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-muted-foreground"
                        title={t('herdr.simulator.popOut')}
                        onClick={() => {
                            void window.almaSimulator?.popOut({ ...target, name });
                            simulatorDock.set(null);
                        }}
                    >
                        <PictureInPicture2 className="size-3.5" />
                    </Button>
                )}
                <Button
                    size="icon-xs"
                    variant="ghost"
                    className="text-muted-foreground"
                    title={t('herdr.simulator.close')}
                    onClick={() => simulatorDock.set(null)}
                >
                    <X className="size-3.5" />
                </Button>
            </div>
            <SimulatorScreen
                live={live}
                state={state}
                hostName={hostName}
                autoFocus
                onShortcut={act}
                videoRef={video}
                android={android}
                className="mx-3 mb-3"
            />
        </div>
    );
}

/** The simulator popped out: the whole window is the device, its bar shows on hover. */
/**
 * Room around the device in its own window, as iPhone Mirroring has: a title
 * bar above the screen and a rim around it, clear until the pointer comes to
 * the top edge or the rim. Kept in step with FRAME in electron/simulator-window.ts.
 */
const FRAME = { top: 36, side: 8, bottom: 8 };
/** How far down into the screen the pointer still brings the frame up. */
const FRAME_REACH = 28;
const RESIZE_EDGES = [
    { edge: 'n', className: 'inset-x-3 top-0 h-1.5 cursor-ns-resize' },
    { edge: 's', className: 'inset-x-3 bottom-0 h-1.5 cursor-ns-resize' },
    { edge: 'w', className: 'inset-y-3 left-0 w-1.5 cursor-ew-resize' },
    { edge: 'e', className: 'inset-y-3 right-0 w-1.5 cursor-ew-resize' },
    { edge: 'nw', className: 'left-0 top-0 size-3 cursor-nwse-resize' },
    { edge: 'ne', className: 'right-0 top-0 size-3 cursor-nesw-resize' },
    { edge: 'sw', className: 'bottom-0 left-0 size-3 cursor-nesw-resize' },
    { edge: 'se', className: 'bottom-0 right-0 size-3 cursor-nwse-resize' },
] as const;

/** A frame edge or corner: dragged, the window grows or shrinks in the device's shape. */
function ResizeHandle({ edge, className, onActive }: { edge: string; className: string; onActive: (on: boolean) => void }) {
    const from = useRef<{ x: number; y: number } | null>(null);
    return (
        <div
            className={cn('absolute z-20 [-webkit-app-region:no-drag]', className)}
            onPointerDown={e => {
                if (e.button !== 0) return;
                e.preventDefault();
                e.currentTarget.setPointerCapture(e.pointerId);
                from.current = { x: e.screenX, y: e.screenY };
                onActive(true);
                void window.almaSimulator?.resizeStart();
            }}
            onPointerMove={e => {
                if (!from.current) return;
                void window.almaSimulator?.resize(edge, e.screenX - from.current.x, e.screenY - from.current.y);
            }}
            onPointerUp={() => {
                from.current = null;
                onActive(false);
            }}
            onPointerCancel={() => {
                from.current = null;
                onActive(false);
            }}
        />
    );
}

export function SimulatorWindow({ backend, target, hostName }: { backend: HerdrBackend; target: DockedSimulator; hostName: string }) {
    const { t } = useI18n();
    const { live, state } = useSimulatorLive(backend, target.udid);
    const name = state.name ?? target.name ?? t('herdr.simulator.title');
    const { video, stillRef, act } = useSimulatorActions(live, name, true);
    stillRef.current = state.still;
    const android = isAndroidSimulator(target.udid);
    const [onTop, setOnTop] = useState(false);

    // The frame comes up when the pointer reaches the top edge or the rim, and
    // stays while it is there, a menu from it is open, or a resize is going on.
    const [frame, setFrame] = useState(false);
    const resizing = useRef(false);
    const hideTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    useEffect(() => {
        const show = () => {
            if (hideTimer.current) clearTimeout(hideTimer.current);
            hideTimer.current = null;
            setFrame(true);
        };
        const hideSoon = (ms: number) => {
            if (hideTimer.current || resizing.current) return;
            hideTimer.current = setTimeout(() => {
                hideTimer.current = null;
                if (!resizing.current && !document.querySelector('[role="menu"]')) setFrame(false);
            }, ms);
        };
        const onMove = (e: MouseEvent) => {
            const inMenu = e.target instanceof Element && !!e.target.closest('[role="menu"]');
            const { clientX: x, clientY: y } = e;
            const onRim = y < FRAME.top + FRAME_REACH || x < FRAME.side || x > window.innerWidth - FRAME.side || y > window.innerHeight - FRAME.bottom;
            if (inMenu || onRim || resizing.current) show();
            else hideSoon(700);
        };
        const onLeave = () => hideSoon(400);
        document.addEventListener('mousemove', onMove);
        document.documentElement.addEventListener('mouseleave', onLeave);
        return () => {
            document.removeEventListener('mousemove', onMove);
            document.documentElement.removeEventListener('mouseleave', onLeave);
            if (hideTimer.current) clearTimeout(hideTimer.current);
        };
    }, []);

    useEffect(() => {
        document.title = name;
    }, [name]);
    useEffect(() => {
        if (state.width && state.height) void window.almaSimulator?.shape(state.width, state.height);
    }, [state.width, state.height]);

    return (
        <div className="relative h-screen w-screen overflow-hidden bg-transparent select-none">
            {/* The frame: a window around the device, as iPhone Mirroring shows on hover. */}
            <div
                className={cn(
                    'pointer-events-none absolute inset-0 rounded-[14px] bg-neutral-900/95 shadow-[inset_0_0_0_0.5px_rgba(255,255,255,0.14)] transition-opacity duration-150',
                    frame ? 'opacity-100' : 'opacity-0'
                )}
            />
            {/* The title bar, above the screen: it moves the window and holds the buttons. */}
            <div
                style={{ height: FRAME.top, paddingInline: FRAME.side + 6 }}
                className={cn(
                    'absolute inset-x-0 top-0 z-10 flex items-center gap-1 text-white transition-opacity duration-150 [-webkit-app-region:drag]',
                    frame ? 'opacity-100' : 'pointer-events-none opacity-0'
                )}
            >
                <span className="min-w-0 flex-1 truncate text-left text-[12px] font-medium">
                    {name}
                    <span className="text-white/55"> · {hostName}</span>
                </span>
                <div className="flex items-center gap-0.5 [-webkit-app-region:no-drag]" onMouseDown={e => e.preventDefault()}>
                    {android && (
                        <Button
                            size="icon-xs"
                            variant="ghost"
                            className="text-white/80 hover:bg-white/15 hover:text-white"
                            title={t('herdr.simulator.back')}
                            onClick={() => act('back')}
                        >
                            <ArrowLeft className="size-3.5" />
                        </Button>
                    )}
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-white/80 hover:bg-white/15 hover:text-white"
                        title={t(android ? 'herdr.simulator.homeAndroid' : 'herdr.simulator.home')}
                        onClick={() => act('home')}
                    >
                        <Circle className="size-3.5" />
                    </Button>
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-white/80 hover:bg-white/15 hover:text-white"
                        title={t('herdr.simulator.screenshot')}
                        onClick={() => act('screenshot')}
                    >
                        <Camera className="size-3.5" />
                    </Button>
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-white/80 hover:bg-white/15 hover:text-white"
                        title={t('herdr.simulator.rotate')}
                        onClick={() => act('rotateLeft')}
                    >
                        <RotateCcw className="size-3.5" />
                    </Button>
                    <HardwareMenu act={act} android={android} triggerClassName="text-white/80 hover:bg-white/15 hover:text-white" />
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className={cn('hover:bg-white/15 hover:text-white', onTop ? 'text-white' : 'text-white/80')}
                        title={t('herdr.simulator.keepOnTop')}
                        aria-pressed={onTop}
                        onClick={() => void window.almaSimulator?.pin(!onTop).then(setOnTop)}
                    >
                        <Pin className={cn('size-3.5', onTop && 'fill-current')} />
                    </Button>
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-white/80 hover:bg-white/15 hover:text-white"
                        title={t('herdr.simulator.dock')}
                        onClick={() => void window.almaSimulator?.dock({ ...target, name })}
                    >
                        <PanelRightClose className="size-3.5" />
                    </Button>
                    <Button
                        size="icon-xs"
                        variant="ghost"
                        className="text-white/80 hover:bg-white/15 hover:text-white"
                        title={t('herdr.simulator.close')}
                        onClick={() => window.close()}
                    >
                        <X className="size-3.5" />
                    </Button>
                </div>
            </div>
            <div style={{ top: FRAME.top, left: FRAME.side, right: FRAME.side, bottom: FRAME.bottom }} className="absolute flex">
                <SimulatorScreen live={live} state={state} hostName={hostName} autoFocus onShortcut={act} videoRef={video} android={android} />
            </div>
            {frame &&
                RESIZE_EDGES.map(h => (
                    <ResizeHandle
                        key={h.edge}
                        edge={h.edge}
                        className={h.className}
                        onActive={on => {
                            resizing.current = on;
                        }}
                    />
                ))}
        </div>
    );
}

/** The header button: pick a simulator to dock, or bring this Mac's Simulator.app forward. */
export function SimulatorButton({ backend, local }: { backend: HerdrBackend; local: boolean }) {
    const { t } = useI18n();
    const docked = useDockedSimulator();
    if (local) {
        if (!isMac || !window.almaSimulator) return null;
        return (
            <Button
                size="icon-sm"
                variant="ghost"
                className="-mr-1.5 text-muted-foreground hover:text-foreground"
                title={t('herdr.simulator.openLocal')}
                onClick={() => void window.almaSimulator?.openLocal()}
            >
                <Smartphone className="size-4" />
            </Button>
        );
    }
    const open = docked?.host === backend.hostId;
    return (
        <SimulatorPicker
            backend={backend}
            current={open ? docked.udid : undefined}
            onPick={d => simulatorDock.set({ host: backend.hostId, udid: d.udid, name: d.name })}
        >
            <Button
                size="icon-sm"
                variant="ghost"
                className={cn('-mr-1.5 hover:text-foreground', open ? 'text-foreground' : 'text-muted-foreground')}
                title={t('herdr.simulator.open')}
            >
                <Smartphone className="size-4" />
            </Button>
        </SimulatorPicker>
    );
}
