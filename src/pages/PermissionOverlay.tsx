/**
 * PermissionOverlay — small helper bar anchored below the System Settings
 * window while the user grants a permission.
 *
 * The user already saw the in-app pre-permission modal explaining WHY.
 * This overlay's only job is the last-mile guidance:
 *
 *   - Accessibility: a draggable tile with the real Alma icon. Dropping it
 *     onto the Accessibility list adds Alma automatically (same native
 *     gesture as dragging the app out of Finder — which is also offered as
 *     an escape hatch, mirroring Codex's "Show app in Finder" flow).
 *   - Screen Recording: that pane has no drop target, so we point at the
 *     toggle next to Alma instead.
 *
 * Main process owns positioning/anchoring (tracked to the Settings window
 * frame); we render flat, quiet chrome that follows the SYSTEM appearance
 * (not the app theme — this floats next to System Settings, which always
 * follows the OS).
 */

import { useEffect, useMemo, useState } from 'react';
import i18n from '@/lib/i18n';
import { useLocation } from 'react-router-dom';
import { ArrowUp, Check } from 'lucide-react';
import type { PermissionKey, PlatformPermissions } from '@/hooks/usePermissions';
import { useAppIconSrc } from '@/hooks';

type Status = 'granted' | 'denied' | 'unsupported';

/** Follow the OS appearance, independent of the in-app theme setting. */
function useSystemDark(): boolean {
    const [dark, setDark] = useState(() => window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false);
    useEffect(() => {
        const mq = window.matchMedia('(prefers-color-scheme: dark)');
        const onChange = (e: MediaQueryListEvent) => setDark(e.matches);
        mq.addEventListener('change', onChange);
        return () => mq.removeEventListener('change', onChange);
    }, []);
    return dark;
}

interface Palette {
    cardBg: string;
    cardBorder: string;
    tileBg: string;
    tileBorder: string;
    text: string;
    subText: string;
    link: string;
    green: string;
}

function usePalette(): Palette {
    const dark = useSystemDark();
    return useMemo(
        () =>
            dark
                ? {
                      cardBg: 'rgba(40, 40, 42, 0.88)',
                      cardBorder: 'rgba(255, 255, 255, 0.12)',
                      tileBg: 'rgba(255, 255, 255, 0.07)',
                      tileBorder: 'rgba(255, 255, 255, 0.12)',
                      text: 'rgba(255, 255, 255, 0.92)',
                      subText: 'rgba(255, 255, 255, 0.55)',
                      link: '#409cff',
                      green: '#30d158',
                  }
                : {
                      cardBg: 'rgba(246, 246, 248, 0.88)',
                      cardBorder: 'rgba(0, 0, 0, 0.10)',
                      tileBg: 'rgba(255, 255, 255, 0.85)',
                      tileBorder: 'rgba(0, 0, 0, 0.08)',
                      text: 'rgba(0, 0, 0, 0.88)',
                      subText: 'rgba(0, 0, 0, 0.5)',
                      link: '#0071e3',
                      green: '#34c759',
                  },
        [dark]
    );
}

export function PermissionOverlay() {
    const location = useLocation();
    // The key the overlay should guide. Defaults to 'accessibility' for
    // backward compatibility with main paths that don't pass it yet.
    const permissionKey = useMemo<PermissionKey>(() => {
        const search = location.search ?? '';
        const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search);
        const k = params.get('key');
        return k === 'screen_recording' ? 'screen_recording' : 'accessibility';
    }, [location.search]);

    if (permissionKey === 'screen_recording') {
        return <ScreenRecordingOverlay />;
    }
    return <AccessibilityOverlay />;
}

/**
 * The tile the user grabs — styled like a System Settings list row with the
 * real app icon, so what they pick up matches what lands in the list.
 */
function AppTile({ palette, granted, trailing }: { palette: Palette; granted: boolean; trailing?: React.ReactNode }) {
    const almaIcon = useAppIconSrc();
    return (
        <>
            <img src={almaIcon} alt="" draggable={false} className="size-7 shrink-0 select-none" />
            <span className="select-none text-[13px] font-semibold" style={{ color: palette.text }}>
                Alma
            </span>
            {granted ? <Check className="size-4" style={{ color: palette.green }} strokeWidth={2.5} /> : trailing}
        </>
    );
}

function AccessibilityOverlay() {
    const palette = usePalette();
    const [status, setStatus] = useState<Status>('denied');

    useEffect(() => {
        window.accessibility?.getStatus().then(s => setStatus(s ?? 'denied'));
        const off = window.accessibility?.onStatusChanged(setStatus);
        return () => {
            off?.();
        };
    }, []);

    const granted = status === 'granted';

    const handleDragStart = (e: React.DragEvent) => {
        // Swap the HTML5 drag for a native macOS file-drag of the .app
        // bundle. Dropping it on the Accessibility list adds Alma to it.
        e.preventDefault();
        if (granted) return;
        window.accessibility?.startDrag();
    };

    const handleRevealInFinder = () => {
        void window.accessibility?.revealInFinder();
    };

    return (
        <OverlayShell palette={palette}>
            <div
                draggable={!granted}
                onDragStart={handleDragStart}
                className={`flex h-11 shrink-0 select-none items-center gap-2 rounded-[10px] border px-2.5 pr-3 ${
                    granted ? '' : 'cursor-grab active:cursor-grabbing'
                }`}
                style={{ background: palette.tileBg, borderColor: palette.tileBorder }}
                title={granted ? 'Access granted' : 'Drag onto the Accessibility list above'}
            >
                <AppTile palette={palette} granted={granted} />
            </div>

            <div className="flex min-w-0 flex-1 flex-col gap-[3px]">
                {granted ? (
                    <>
                        <div className="text-[13px] font-medium leading-tight" style={{ color: palette.text }}>
                            Accessibility enabled
                        </div>
                        <div className="text-[11px] leading-snug" style={{ color: palette.subText }}>
                            All set — this will close itself.
                        </div>
                    </>
                ) : (
                    <>
                        <div className="text-[13px] font-medium leading-tight" style={{ color: palette.text }}>
                            Drag Alma into the Accessibility list above
                        </div>
                        <div className="text-[11px] leading-snug" style={{ color: palette.subText }}>
                            Doesn't work?{' '}
                            <button type="button" onClick={handleRevealInFinder} className="cursor-pointer hover:underline" style={{ color: palette.link }}>
                                Show Alma in Finder
                            </button>{' '}
                            and drag the app from there.
                        </div>
                    </>
                )}
            </div>
        </OverlayShell>
    );
}

/**
 * Screen Recording overlay — no drag-to-add (the SR pane uses a toggle,
 * not a drop target). The tile points up at the Alma row right above us,
 * and a relaunch hint fades in after a few seconds in case macOS is
 * waiting on a restart for the new grant to take effect.
 */
function ScreenRecordingOverlay() {
    const palette = usePalette();
    const [granted, setGranted] = useState(false);
    const [showRelaunchHint, setShowRelaunchHint] = useState(false);

    useEffect(() => {
        const apply = (perms: PlatformPermissions) => {
            const sr = perms.items.find(i => i.key === 'screen_recording');
            if (sr) setGranted(sr.granted);
        };
        window.permissions?.getAll().then(apply);
        const off = window.permissions?.onStatusChanged(apply);
        // After 8s without a flip, the user is probably stuck on "I clicked
        // it but nothing happened" — surface the relaunch escape hatch.
        const t = window.setTimeout(() => setShowRelaunchHint(true), 8000);
        return () => {
            off?.();
            window.clearTimeout(t);
        };
    }, []);

    return (
        <OverlayShell palette={palette}>
            <div
                className="flex h-11 shrink-0 select-none items-center gap-2 rounded-[10px] border px-2.5 pr-3"
                style={{ background: palette.tileBg, borderColor: palette.tileBorder }}
            >
                <AppTile
                    palette={palette}
                    granted={granted}
                    trailing={
                        <ArrowUp
                            className="size-4"
                            style={{ color: palette.link, animation: 'permission-overlay-bob 1.4s ease-in-out infinite' }}
                            strokeWidth={2.25}
                        />
                    }
                />
            </div>

            <div className="flex min-w-0 flex-1 flex-col gap-[3px]">
                {granted ? (
                    <>
                        <div className="text-[13px] font-medium leading-tight" style={{ color: palette.text }}>
                            Screen Recording enabled
                        </div>
                        <div className="text-[11px] leading-snug" style={{ color: palette.subText }}>
                            All set — this will close itself.
                        </div>
                    </>
                ) : (
                    <>
                        <div className="text-[13px] font-medium leading-tight" style={{ color: palette.text }}>
                            Turn on the switch next to Alma above
                        </div>
                        <div className="text-[11px] leading-snug" style={{ color: palette.subText }}>
                            {showRelaunchHint
                                ? 'Already on but nothing happens? Quit and relaunch Alma — macOS sometimes caches the old denial.'
                                : "Don't see Alma in the list? It appears after the first capture attempt — try scrolling."}
                        </div>
                    </>
                )}
            </div>
        </OverlayShell>
    );
}

function OverlayShell({ palette, children }: { palette: Palette; children: React.ReactNode }) {
    const handleClose = () => {
        window.accessibility?.closeOverlay();
    };

    return (
        <div className="h-screen w-screen overflow-hidden" style={{ background: 'transparent' }}>
            <div
                className="m-1.5 flex h-[calc(100%-0.75rem)] items-center gap-3 rounded-[14px] border py-2.5 pl-2.5 pr-2"
                style={{
                    background: palette.cardBg,
                    borderColor: palette.cardBorder,
                    backdropFilter: 'blur(40px) saturate(180%)',
                    WebkitBackdropFilter: 'blur(40px) saturate(180%)',
                }}
            >
                {children}
                <button
                    type="button"
                    onClick={handleClose}
                    className="flex size-[22px] shrink-0 cursor-pointer items-center justify-center self-start rounded-full text-[13px] leading-none transition-colors hover:bg-black/10 dark:hover:bg-white/10"
                    style={{ color: palette.subText }}
                    title={i18n.t('common.dismiss')}
                >
                    ×
                </button>
            </div>

            <style>{`
                @keyframes permission-overlay-bob {
                    0%, 100% { transform: translateY(1px); opacity: 1; }
                    50% { transform: translateY(-2px); opacity: 0.65; }
                }
            `}</style>
        </div>
    );
}
