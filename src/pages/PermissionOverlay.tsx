/**
 * PermissionOverlay — Permiso-style overlay shown anchored to the bottom
 * of the System Settings window.
 *
 * The user already saw the in-app pre-permission modal explaining WHY.
 * This overlay's only job is the **drag affordance**: an obvious row that
 * looks like a System Settings list entry, with a label "Drag Alma to the
 * list above to allow Accessibility". The user grabs the row and drops it
 * into the Accessibility list right above the overlay.
 *
 * Main process owns positioning/anchoring; we just render and forward the
 * native drag gesture via IPC.
 */

import { useEffect, useMemo, useState } from 'react';
import { useLocation } from 'react-router-dom';
import { ArrowUp, CheckCircle2 } from 'lucide-react';
import type { PermissionKey, PlatformPermissions } from '@/hooks/usePermissions';

type Status = 'granted' | 'denied' | 'unsupported';

/**
 * Render the draggable row to a PNG dataURL the OS can use as the drag
 * image. Hand-drawn (rather than html2canvas-style DOM snapshot) for
 * pixel-perfect crispness and zero runtime deps.
 *
 * Visually mirrors the live React row: light pill bg, gradient icon
 * square with "A", "Alma" label. Drawn at 2x for retina, then we let
 * NativeImage downscale.
 */
function renderRowAsDataUrl(): string | undefined {
    try {
        const dpr = Math.max(2, window.devicePixelRatio || 2);
        const w = 200;
        const h = 44;
        const canvas = document.createElement('canvas');
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
        const ctx = canvas.getContext('2d');
        if (!ctx) return undefined;
        ctx.scale(dpr, dpr);

        // Subtle drop shadow so the row reads as "lifted off the surface"
        // when it's flying with the cursor.
        ctx.shadowColor = 'rgba(0, 0, 0, 0.18)';
        ctx.shadowBlur = 8;
        ctx.shadowOffsetY = 2;

        // Pill background
        ctx.fillStyle = 'rgba(255, 255, 255, 0.97)';
        roundRect(ctx, 1, 1, w - 2, h - 2, 10);
        ctx.fill();

        // Reset shadow before drawing inner contents
        ctx.shadowColor = 'transparent';
        ctx.shadowBlur = 0;
        ctx.shadowOffsetY = 0;

        // Pill border
        ctx.strokeStyle = 'rgba(0, 0, 0, 0.06)';
        ctx.lineWidth = 1;
        roundRect(ctx, 1, 1, w - 2, h - 2, 10);
        ctx.stroke();

        // Gradient icon square
        const ix = 8;
        const iy = 8;
        const isz = 28;
        const grad = ctx.createLinearGradient(ix, iy, ix + isz, iy + isz);
        grad.addColorStop(0, '#8B5CF6');
        grad.addColorStop(1, '#A855F7');
        ctx.fillStyle = grad;
        roundRect(ctx, ix, iy, isz, isz, 6);
        ctx.fill();

        // Icon glyph
        ctx.fillStyle = '#ffffff';
        ctx.font = 'bold 18px -apple-system, BlinkMacSystemFont, "SF Pro Display", system-ui';
        ctx.textBaseline = 'middle';
        ctx.textAlign = 'center';
        ctx.fillText('A', ix + isz / 2, iy + isz / 2 + 1);

        // Label
        ctx.fillStyle = '#1c1c1e';
        ctx.font = '600 14px -apple-system, BlinkMacSystemFont, "SF Pro Text", system-ui';
        ctx.textBaseline = 'middle';
        ctx.textAlign = 'left';
        ctx.fillText('Alma', ix + isz + 10, h / 2);

        return canvas.toDataURL('image/png');
    } catch {
        return undefined;
    }
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number): void {
    const radius = Math.min(r, w / 2, h / 2);
    ctx.beginPath();
    ctx.moveTo(x + radius, y);
    ctx.lineTo(x + w - radius, y);
    ctx.quadraticCurveTo(x + w, y, x + w, y + radius);
    ctx.lineTo(x + w, y + h - radius);
    ctx.quadraticCurveTo(x + w, y + h, x + w - radius, y + h);
    ctx.lineTo(x + radius, y + h);
    ctx.quadraticCurveTo(x, y + h, x, y + h - radius);
    ctx.lineTo(x, y + radius);
    ctx.quadraticCurveTo(x, y, x + radius, y);
    ctx.closePath();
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

function AccessibilityOverlay() {
    const [status, setStatus] = useState<Status>('denied');
    const [didDrag, setDidDrag] = useState(false);

    useEffect(() => {
        window.accessibility?.getStatus().then(s => setStatus(s ?? 'denied'));
        const off = window.accessibility?.onStatusChanged(setStatus);
        return () => {
            off?.();
        };
    }, []);

    const granted = status === 'granted';

    const handleMouseDown = (e: React.MouseEvent) => {
        if (granted) return;
        e.preventDefault();
        setDidDrag(true);
        // Render a custom drag preview that visually matches the row the
        // user grabbed. Without this the OS shows a generic file-icon next
        // to the cursor — Permiso's secret sauce is making it feel like
        // the row itself lifts up and follows.
        const iconDataUrl = renderRowAsDataUrl();
        window.accessibility?.startDrag({ iconDataUrl });
    };

    const handleClose = () => {
        window.accessibility?.closeOverlay();
    };

    return (
        <OverlayShell onClose={handleClose}>
            {/* Draggable list-row — styled to look like a System Settings entry */}
            <div
                onMouseDown={handleMouseDown}
                className={`group relative flex h-11 cursor-grab select-none items-center gap-2.5 rounded-lg border px-2 transition-all active:cursor-grabbing ${
                    granted ? 'border-emerald-500/30 bg-emerald-500/8' : 'border-black/5 bg-white/80 hover:border-blue-400/40 hover:bg-white'
                }`}
                style={{ minWidth: 200, boxShadow: granted ? undefined : '0 1px 2px rgba(0,0,0,0.04)' }}
                title={granted ? 'Access granted' : 'Drag onto the Accessibility list →'}
            >
                <div
                    className="flex h-7 w-7 flex-shrink-0 items-center justify-center rounded-md bg-gradient-to-br from-violet-500 to-purple-600 text-white shadow-sm"
                    style={{ boxShadow: '0 1px 2px rgba(0,0,0,0.15)' }}
                >
                    <span className="text-base font-bold">A</span>
                </div>
                <span className="truncate text-[13px] font-medium text-zinc-900">Alma</span>
                {!granted && !didDrag && (
                    <span
                        className="ml-1 flex h-4 items-center rounded-full bg-blue-500 px-1.5 text-[10px] font-semibold text-white"
                        style={{ animation: 'permiso-pulse 1.6s ease-in-out infinite' }}
                    >
                        drag
                    </span>
                )}
            </div>

            <div className="flex flex-1 flex-col gap-0.5">
                {granted ? (
                    <div className="flex items-center gap-1.5 text-[13px] font-medium text-emerald-700">
                        <CheckCircle2 className="h-4 w-4" />
                        Accessibility enabled — closing in a sec…
                    </div>
                ) : (
                    <>
                        <div className="text-[13px] font-medium leading-tight text-zinc-900">Drag Alma to the list above to allow Accessibility</div>
                        <div className="text-[11px] leading-tight text-zinc-500">
                            Or click the <span className="font-semibold">+</span> in System Settings and pick Alma.app from /Applications.
                        </div>
                    </>
                )}
            </div>
        </OverlayShell>
    );
}

/**
 * Screen Recording overlay — no drag-to-add (the SR pane uses a toggle,
 * not a drop target). Instead we render an upward arrow that draws the
 * eye to the Alma row right above us, and a relaunch hint that fades in
 * after a few seconds in case macOS is waiting on a restart for the new
 * grant to take effect.
 */
function ScreenRecordingOverlay() {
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

    const handleClose = () => {
        window.accessibility?.closeOverlay();
    };

    return (
        <OverlayShell onClose={handleClose}>
            {/* Upward-pointing arrow puck — same footprint as the AX drag-row
             * so the overlay frame lays out identically. The pulse draws the
             * eye toward the list above. */}
            <div
                className="relative flex h-11 select-none items-center justify-center rounded-lg border border-black/5 bg-white/80 px-3"
                style={{ minWidth: 200, boxShadow: '0 1px 2px rgba(0,0,0,0.04)' }}
            >
                <div
                    className="flex h-7 w-7 flex-shrink-0 items-center justify-center rounded-md bg-gradient-to-br from-violet-500 to-purple-600 text-white shadow-sm"
                    style={{ boxShadow: '0 1px 2px rgba(0,0,0,0.15)' }}
                >
                    <span className="text-base font-bold">A</span>
                </div>
                <ArrowUp className="ml-2 h-5 w-5 text-blue-500" style={{ animation: granted ? undefined : 'permiso-bob 1.4s ease-in-out infinite' }} />
            </div>

            <div className="flex flex-1 flex-col gap-0.5">
                {granted ? (
                    <div className="flex items-center gap-1.5 text-[13px] font-medium text-emerald-700">
                        <CheckCircle2 className="h-4 w-4" />
                        Screen Recording enabled — closing in a sec…
                    </div>
                ) : (
                    <>
                        <div className="text-[13px] font-medium leading-tight text-zinc-900">Toggle the switch next to Alma above</div>
                        <div className="text-[11px] leading-tight text-zinc-500">
                            {showRelaunchHint
                                ? 'Already on but nothing happens? Quit and relaunch Alma — macOS sometimes caches the old denial.'
                                : "If you don't see Alma in the list, scroll the list — macOS adds it after the first capture attempt."}
                        </div>
                    </>
                )}
            </div>
        </OverlayShell>
    );
}

function OverlayShell({ onClose, children }: { onClose: () => void; children: React.ReactNode }) {
    return (
        <div className="h-screen w-screen overflow-hidden" style={{ background: 'transparent' }}>
            <div
                className="m-1.5 flex h-[calc(100%-0.75rem)] items-center gap-3 rounded-2xl border border-black/10 px-3 py-2 shadow-2xl dark:border-white/10"
                style={{
                    background: 'rgba(245, 245, 247, 0.92)',
                    backdropFilter: 'blur(28px) saturate(150%)',
                    WebkitBackdropFilter: 'blur(28px) saturate(150%)',
                }}
            >
                {children}
                <button
                    onClick={onClose}
                    className="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-full text-zinc-400 transition-colors hover:bg-black/5 hover:text-zinc-700"
                    title="Dismiss"
                >
                    ×
                </button>
            </div>

            <style>{`
                @keyframes permiso-pulse {
                    0%, 100% { opacity: 1; transform: translateX(0); }
                    50% { opacity: 0.7; transform: translateX(2px); }
                }
                @keyframes permiso-bob {
                    0%, 100% { transform: translateY(0); opacity: 1; }
                    50% { transform: translateY(-3px); opacity: 0.7; }
                }
            `}</style>
        </div>
    );
}
