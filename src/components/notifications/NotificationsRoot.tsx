import { AnimatePresence, motion, type PanInfo } from 'framer-motion';
import i18n from '@/lib/i18n';
import { X } from 'lucide-react';
import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { AlmaNotification, type AlmaNotificationStatus } from '@/types/notification';
import almaIconUrl from '@/assets/alma-icon.png';
import { playNotificationChime } from './chime';
import { speakOnce } from '@/lib/ttsPlayer';
import { settingsApiService } from '@/services/settingsApiService';

/**
 * Read a notification aloud with the on-device voice, but only when the
 * "read notifications aloud" toggle is on. Best-effort: settings fetch or
 * synthesis failures are swallowed so a notification never blocks on TTS.
 */
async function maybeSpeakNotification(notif: AlmaNotification): Promise<void> {
    try {
        const settings = await settingsApiService.loadSettings();
        if (!settings?.tts?.readNotifications) return;
        const text = [notif.title, notif.message].filter(Boolean).join('. ');
        if (text.trim()) {
            void speakOnce(text);
        }
    } catch {
        // ignore
    }
}

/**
 * Renderer-side counterpart to NotificationsManager. Subscribes to
 * `alma-notification:show`, runs the entry/exit animation, and ships
 * dismiss / action / hover events back to main.
 *
 * Visual language is intentionally Littlebird-tight: every text size is
 * `text-xs`; hierarchy comes from font weight and color, not size jumps.
 * The card is dense like Notification Center's: the title, where it is from
 * and its status on one row, then up to three lines of what happened.
 *
 * The hover dance is what makes it feel weightless: while the cursor is
 * OFF the card, main is told to `setIgnoreMouseEvents(true, {forward:true})`
 * so background apps still get clicks; on enter we flip it off so the ✕
 * button is interactive; on leave we flip it back on.
 */

const bridge = () => window.notificationWindow;

const SWIPE_DISMISS_THRESHOLD = 80;
const SWIPE_VELOCITY_THRESHOLD = 500;
const DEFAULT_AUTO_DISMISS_MS = 5_000;

type AnimState = 'enter' | 'exit';

interface CtxValue {
    queueCount: number;
    dismiss: () => void;
    clearAll: () => void;
}

const NotificationCtx = createContext<CtxValue | null>(null);
const useNotificationCtx = () => {
    const v = useContext(NotificationCtx);
    if (!v) throw new Error('NotificationCtx missing');
    return v;
};
const HoverCtx = createContext(false);

export function NotificationsRoot() {
    const [active, setActive] = useState<AlmaNotification | null>(null);
    const [animState, setAnimState] = useState<AnimState>('enter');
    const [queueCount, setQueueCount] = useState(0);

    useEffect(() => {
        const api = bridge();
        if (!api) return;
        const offShow = api.onShow((payload: unknown) => {
            setAnimState('enter');
            const notif = payload as AlmaNotification;
            setActive(notif);
            void maybeSpeakNotification(notif);
        });
        const offQueue = api.onQueueChanged(count => setQueueCount(count));
        return () => {
            offShow();
            offQueue();
        };
    }, []);

    const dismiss = useCallback(() => {
        bridge()?.setClickThrough(true);
        setAnimState('exit');
    }, []);

    const clearAll = useCallback(() => {
        bridge()?.setClickThrough(true);
        setAnimState('exit');
        bridge()?.sendClearAll();
    }, []);

    const handleExitComplete = useCallback(() => {
        if (!active) return;
        setActive(null);
        bridge()?.sendDismiss();
    }, [active]);

    return (
        <NotificationCtx.Provider value={{ queueCount, dismiss, clearAll }}>
            <div
                className="flex h-screen w-screen items-start justify-end pt-4 pr-5"
                style={
                    {
                        WebkitFontSmoothing: 'antialiased',
                        MozOsxFontSmoothing: 'grayscale',
                        // Slightly looser tracking helps the all-text-xs/sm
                        // hierarchy breathe; macOS uses similar values for
                        // notification typography in SF Pro.
                        letterSpacing: '-0.005em',
                    } as React.CSSProperties
                }
            >
                <AnimatePresence mode="wait" onExitComplete={handleExitComplete}>
                    {active && animState === 'enter' && <NotificationFrame key={active.id} notification={active} />}
                </AnimatePresence>
            </div>
        </NotificationCtx.Provider>
    );
}

function NotificationFrame({ notification }: { notification: AlmaNotification }) {
    const { dismiss, clearAll, queueCount } = useNotificationCtx();
    const [hovered, setHovered] = useState(false);
    const presentedRef = useRef(false);
    const frameRef = useRef<HTMLDivElement>(null);

    // Report the card's untransformed layout box so main can hit-test the
    // cursor against it on Windows, where click-through can't forward
    // mouse moves without a system-wide hook.
    useEffect(() => {
        const el = frameRef.current;
        if (!el) return;
        const report = () => bridge()?.setCardRect?.({ x: el.offsetLeft, y: el.offsetTop, width: el.offsetWidth, height: el.offsetHeight });
        report();
        const ro = new ResizeObserver(report);
        ro.observe(el);
        return () => {
            ro.disconnect();
            bridge()?.setCardRect?.(null);
        };
    }, []);

    // Single chime per notification, tied to its id so re-renders don't
    // double-fire. We schedule slightly after mount so the strike lands
    // together with the spring entrance — feels more cohesive than chiming
    // before the card has visually arrived.
    useEffect(() => {
        const t = setTimeout(() => playNotificationChime(), 30);
        return () => clearTimeout(t);
    }, [notification.id]);

    const handleMouseEnter = () => {
        bridge()?.setClickThrough(false);
        setHovered(true);
    };
    const handleMouseLeave = () => {
        bridge()?.setClickThrough(true);
        setHovered(false);
    };

    const handleDragEnd = (_: unknown, info: PanInfo) => {
        if (info.offset.x > SWIPE_DISMISS_THRESHOLD || info.velocity.x > SWIPE_VELOCITY_THRESHOLD) {
            dismiss();
        }
    };

    const handleAnimationComplete = (latest: { opacity?: number }) => {
        if (presentedRef.current) return;
        if ((latest.opacity ?? 0) >= 0.95) {
            presentedRef.current = true;
            bridge()?.sendPresented(notification.id);
        }
    };

    useEffect(() => {
        return () => bridge()?.setClickThrough(true);
    }, []);

    return (
        <motion.div
            ref={frameRef}
            drag="x"
            dragConstraints={{ left: 0, right: 0 }}
            dragElastic={{ left: 0, right: 0.5 }}
            onDragEnd={handleDragEnd}
            initial={{ opacity: 0, y: -18, scale: 0.6, filter: 'blur(2px)' }}
            animate={{ opacity: 1, x: 0, y: 0, scale: 1, filter: 'blur(0px)' }}
            exit={{ opacity: 0, x: 400, transition: { duration: 0.2, ease: 'easeIn' } }}
            transition={{ type: 'spring', stiffness: 300, damping: 24 }}
            style={{ transformOrigin: 'top center' }}
            onMouseEnter={handleMouseEnter}
            onMouseLeave={handleMouseLeave}
            onAnimationComplete={handleAnimationComplete}
            className={[
                'relative cursor-grab active:cursor-grabbing',
                'w-[360px]',
                'rounded-[18px]',
                // Alma's own card colour, all but opaque: a transparent
                // window's `backdrop-filter` can't see the desktop, so a
                // translucent card only showed a muddy tint of the wallpaper.
                'bg-card/[0.96]',
                'text-card-foreground',
                'ring-1 ring-black/[0.05] dark:ring-white/[0.08]',
                // Soft drop shadow + hairline top-edge inset highlight; the
                // inset is what gives macOS-style surfaces their "lifted
                // off the desktop" feel. Toned down vs. opaque card so the
                // highlight doesn't fight the translucency.
                'shadow-[0_12px_32px_-4px_rgba(0,0,0,0.20),0_2px_6px_rgba(0,0,0,0.08),inset_0_1px_0_rgba(255,255,255,0.45)]',
                'dark:shadow-[0_12px_32px_-4px_rgba(0,0,0,0.55),0_2px_6px_rgba(0,0,0,0.30),inset_0_1px_0_rgba(255,255,255,0.06)]',
            ].join(' ')}
        >
            <HoverCtx.Provider value={hovered}>
                <AnimatePresence>
                    {hovered && <DismissButton key="x" onDismiss={dismiss} />}
                    {hovered && queueCount > 0 && <ClearAllButton key="clear" onClearAll={clearAll} />}
                </AnimatePresence>
                <NotificationCard notification={notification} onAutoDismiss={dismiss} />
            </HoverCtx.Provider>
        </motion.div>
    );
}

function NotificationCard({ notification, onAutoDismiss }: { notification: AlmaNotification; onAutoDismiss: () => void }) {
    const dismissMs = resolveAutoDismissMs(notification.autoDismissMs);
    useAutoDismissTimer(dismissMs, onAutoDismiss);

    const handleBodyClick = () => {
        bridge()?.sendClick(notification.id);
        onAutoDismiss();
    };

    const handleAction = (actionId: string, e: React.MouseEvent) => {
        e.stopPropagation();
        bridge()?.sendAction(notification.id, actionId);
        onAutoDismiss();
    };

    const hasActions = !!(notification.actions && notification.actions.length > 0);

    return (
        <div className="relative overflow-hidden rounded-[18px]">
            <div className="flex flex-col gap-2 py-3 pl-3 pr-3.5">
                <button type="button" onClick={handleBodyClick} className="group flex items-start gap-2.5 text-left focus:outline-none">
                    <NotificationIcon iconDataUrl={notification.iconDataUrl} />
                    <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                        <div className="flex min-w-0 items-baseline gap-1.5">
                            <span className="min-w-0 shrink truncate text-left text-[13px] font-semibold leading-[1.35] tracking-tight text-foreground">
                                {notification.title}
                            </span>
                            {notification.subtitle && (
                                <span className="min-w-0 flex-1 truncate text-left text-[11px] leading-[1.35] text-foreground/50">{notification.subtitle}</span>
                            )}
                            <NotificationStatus status={notification.status} cta={notification.cta} />
                        </div>
                        {notification.message && (
                            <div
                                className={[
                                    'whitespace-pre-wrap text-[12px] leading-[1.42] text-foreground/[0.82]',
                                    hasActions ? 'line-clamp-2' : 'line-clamp-3',
                                ].join(' ')}
                            >
                                {notification.message}
                            </div>
                        )}
                    </div>
                </button>
                {hasActions && (
                    <div className="flex justify-end gap-1.5 pl-[42px]">
                        {notification.actions!.map(action => (
                            <button
                                key={action.id}
                                type="button"
                                onClick={e => handleAction(action.id, e)}
                                className={[
                                    'rounded-[8px] px-3 py-[5px] text-[11px] font-medium transition-colors',
                                    action.variant === 'destructive'
                                        ? 'text-destructive hover:bg-destructive/10'
                                        : 'bg-foreground/[0.05] text-foreground/85 hover:bg-foreground/[0.09] hover:text-foreground dark:bg-white/[0.07] dark:hover:bg-white/[0.12]',
                                ].join(' ')}
                            >
                                {action.label}
                            </button>
                        ))}
                    </div>
                )}
            </div>
            <ProgressBar durationMs={dismissMs} />
        </div>
    );
}

function NotificationIcon({ iconDataUrl }: { iconDataUrl?: string }) {
    const src = iconDataUrl || almaIconUrl;
    // No corner-clipping here: the bundled Alma icon already ships with its
    // own macOS-style squircle alpha, and a custom `iconDataUrl` is expected
    // to follow the same convention. Adding a `rounded-*` would crop the
    // iconography. We just paint a soft drop shadow underneath for depth.
    return <img src={src} alt="" className="mt-px size-8 min-w-8 max-w-8 object-contain drop-shadow-[0_1px_2px_rgba(0,0,0,0.18)]" draggable={false} />;
}

/** What happened, at the end of the title row; the card's hint takes its place while hovered. */
function NotificationStatus({ status, cta }: { status?: AlmaNotificationStatus; cta?: string }) {
    const hovered = useContext(HoverCtx);
    if (!status && !cta) return null;
    const showCta = hovered && !!cta;
    return (
        <span className="ml-auto grid shrink-0 justify-items-end text-[11px] font-medium leading-[1.35] text-foreground">
            {status && (
                <span className={['col-start-1 row-start-1 inline-flex items-center gap-1 transition-opacity', showCta ? 'opacity-0' : 'opacity-60'].join(' ')}>
                    <span
                        className={[
                            'size-1.5 rounded-full',
                            status.tone === 'done' ? 'bg-[#30b25b]' : status.tone === 'attention' ? 'bg-[#f0a020]' : 'bg-current',
                        ].join(' ')}
                    />
                    {status.label}
                </span>
            )}
            {cta && <span className={['col-start-1 row-start-1 transition-opacity', showCta ? 'opacity-70' : 'opacity-0'].join(' ')}>{cta}</span>}
        </span>
    );
}

function DismissButton({ onDismiss }: { onDismiss: () => void }) {
    return (
        <motion.button
            type="button"
            onClick={onDismiss}
            initial={{ opacity: 0, scale: 0.6 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={{ opacity: 0, scale: 0.6 }}
            transition={{ type: 'spring', stiffness: 400, damping: 22, mass: 0.6 }}
            whileTap={{ scale: 0.85 }}
            whileHover={{ scale: 1.05 }}
            aria-label={i18n.t('common.dismissNotification')}
            className={[
                'absolute -left-2 -top-2 z-50 flex size-[22px] items-center justify-center',
                'rounded-full bg-card text-muted-foreground hover:text-foreground',
                'ring-1 ring-black/10 dark:ring-white/15',
                'shadow-[0_2px_8px_rgba(0,0,0,0.15),0_1px_2px_rgba(0,0,0,0.10)]',
                'focus:outline-none',
            ].join(' ')}
        >
            <X className="size-3" strokeWidth={2.4} />
        </motion.button>
    );
}

function ClearAllButton({ onClearAll }: { onClearAll: () => void }) {
    return (
        <motion.button
            type="button"
            onClick={onClearAll}
            initial={{ opacity: 0, scale: 0.6, x: -4 }}
            animate={{ opacity: 1, scale: 1, x: 0 }}
            exit={{ opacity: 0, scale: 0.6, x: -4 }}
            transition={{ type: 'spring', stiffness: 400, damping: 22, mass: 0.6 }}
            whileTap={{ scale: 0.92 }}
            whileHover={{ scale: 1.04 }}
            className={[
                'absolute left-5 -top-2 z-50 flex h-[22px] items-center justify-center px-2.5',
                'rounded-full bg-card text-muted-foreground hover:text-foreground',
                'ring-1 ring-black/10 dark:ring-white/15',
                'shadow-[0_2px_8px_rgba(0,0,0,0.15),0_1px_2px_rgba(0,0,0,0.10)]',
                'focus:outline-none',
            ].join(' ')}
        >
            <span className="text-[10px] font-semibold tracking-wide">{i18n.t('common.clearAll')}</span>
        </motion.button>
    );
}

/* ── auto-dismiss with hover-pause ─────────────────────────────────────── */

function resolveAutoDismissMs(value: number | false | undefined): number | null {
    if (value === false) return null;
    if (typeof value === 'number') return value;
    return DEFAULT_AUTO_DISMISS_MS;
}

function useAutoDismissTimer(durationMs: number | null, onComplete: () => void) {
    const hovered = useContext(HoverCtx);
    const remainingRef = useRef(durationMs ?? 0);
    const startedAtRef = useRef<number | null>(null);
    const timeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const onCompleteRef = useRef(onComplete);
    onCompleteRef.current = onComplete;

    useEffect(() => {
        remainingRef.current = durationMs ?? 0;
    }, [durationMs]);

    useEffect(() => {
        if (durationMs === null) return;

        const clear = () => {
            if (timeoutRef.current) {
                clearTimeout(timeoutRef.current);
                timeoutRef.current = null;
            }
        };

        if (hovered) {
            if (startedAtRef.current !== null) {
                const elapsed = performance.now() - startedAtRef.current;
                remainingRef.current = Math.max(0, remainingRef.current - elapsed);
                startedAtRef.current = null;
            }
            clear();
            return;
        }

        startedAtRef.current = performance.now();
        timeoutRef.current = setTimeout(() => {
            startedAtRef.current = null;
            remainingRef.current = 0;
            onCompleteRef.current();
        }, remainingRef.current);

        return clear;
    }, [hovered, durationMs]);
}

/**
 * Slim color stripe along the bottom edge that drains as the auto-dismiss
 * timer ticks down. RAF-driven so the motion stays smooth even under load.
 * No track/background — just a single shrinking bar — keeps the visual
 * weight light, mirroring Littlebird's restraint.
 */
function ProgressBar({ durationMs }: { durationMs: number | null }) {
    const hovered = useContext(HoverCtx);
    const [progress, setProgress] = useState(100);
    const remainingRef = useRef(durationMs ?? 0);
    const startedAtRef = useRef<number | null>(null);
    const rafRef = useRef(0);

    useEffect(() => {
        remainingRef.current = durationMs ?? 0;
        setProgress(durationMs === null ? 0 : 100);
    }, [durationMs]);

    useEffect(() => {
        if (durationMs === null) return;
        const total = durationMs;

        const tick = () => {
            if (startedAtRef.current === null) return;
            const elapsed = performance.now() - startedAtRef.current;
            const remaining = Math.max(0, remainingRef.current - elapsed);
            setProgress((remaining / total) * 100);
            if (remaining > 0) rafRef.current = requestAnimationFrame(tick);
        };

        if (hovered) {
            cancelAnimationFrame(rafRef.current);
            if (startedAtRef.current !== null) {
                remainingRef.current = Math.max(0, remainingRef.current - (performance.now() - startedAtRef.current));
                startedAtRef.current = null;
            }
        } else {
            startedAtRef.current = performance.now();
            rafRef.current = requestAnimationFrame(tick);
        }

        return () => cancelAnimationFrame(rafRef.current);
    }, [hovered, durationMs]);

    if (durationMs === null) return null;

    return (
        <div className="pointer-events-none absolute bottom-0 left-0 right-0 h-[2px]">
            <div className="h-full bg-primary/55 dark:bg-primary/45 transition-[width] duration-150 ease-linear" style={{ width: `${progress}%` }} />
        </div>
    );
}
