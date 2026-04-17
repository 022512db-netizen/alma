/**
 * AccessibilityRequestModal — the in-app pre-permission card.
 *
 * Shown over QuickChat (and reusable in main window) when the live screen
 * probe couldn't run because Alma isn't trusted for Accessibility yet.
 * Mirrors the visual structure of Codex's "Enable Computer Use" modal:
 *
 *   [ App icon ]
 *   Enable QuickChat Live Context
 *   <subtitle explaining the value>
 *
 *   ┌────────────────────────────────────┐
 *   │ icon  Accessibility                │
 *   │       <description>      [Allow]   │
 *   └────────────────────────────────────┘
 *
 * Each row has its own state machine so the user can see "Done ✓" the
 * instant they grant. Clicking Allow calls window.accessibility.startFlow,
 * which opens System Settings + spawns the Permiso-style overlay.
 */

import { useEffect, useRef, useState } from 'react';
import { Accessibility, CheckCircle2, ExternalLink } from 'lucide-react';

interface Props {
    open: boolean;
    onDismiss: () => void;
    /** App display name shown in the title. Defaults to "Alma". */
    appName?: string;
}

type Status = 'granted' | 'denied' | 'unsupported';

export function AccessibilityRequestModal({ open, onDismiss, appName = 'Alma' }: Props) {
    const [status, setStatus] = useState<Status>('denied');
    const [opening, setOpening] = useState(false);

    useEffect(() => {
        if (!open) return;
        let active = true;
        window.accessibility?.getStatus().then(s => {
            if (active) setStatus(s ?? 'denied');
        });
        const off = window.accessibility?.onStatusChanged(s => {
            setStatus(s);
            if (s === 'granted') setOpening(false);
        });
        return () => {
            active = false;
            off?.();
        };
    }, [open]);

    // Auto-dismiss a moment after grant so the user sees the success flash.
    useEffect(() => {
        if (!open || status !== 'granted') return;
        const t = setTimeout(onDismiss, 1500);
        return () => clearTimeout(t);
    }, [open, status, onDismiss]);

    const allowBtnRef = useRef<HTMLButtonElement>(null);

    if (!open) return null;

    const granted = status === 'granted';
    const handleAllow = async () => {
        if (granted || opening) return;
        setOpening(true);
        // Capture the [Allow] button's window-local rect so main can launch
        // the overlay's spring animation FROM this exact button. Visual
        // continuity: the user feels like the overlay flew out of where
        // they just clicked.
        const r = allowBtnRef.current?.getBoundingClientRect();
        const sourceFrame = r ? { x: Math.round(r.left), y: Math.round(r.top), width: Math.round(r.width), height: Math.round(r.height) } : undefined;
        try {
            await window.accessibility?.startFlow({ sourceFrame });
        } catch (err) {
            console.error('[AccessibilityRequestModal] startFlow failed', err);
            setOpening(false);
        }
    };

    return (
        <div
            className="absolute inset-0 z-50 flex items-center justify-center"
            style={{
                background: 'rgba(0, 0, 0, 0.35)',
                backdropFilter: 'blur(8px)',
                WebkitBackdropFilter: 'blur(8px)',
            }}
        >
            <div
                className="mx-4 flex w-[min(440px,calc(100%-2rem))] flex-col items-center gap-4 rounded-2xl border border-white/10 px-6 py-6 shadow-2xl"
                style={{
                    background: 'rgba(28, 28, 30, 0.94)',
                    backdropFilter: 'blur(28px) saturate(150%)',
                    WebkitBackdropFilter: 'blur(28px) saturate(150%)',
                }}
            >
                {/* App icon — gradient placeholder; swap for the real Alma .icns later */}
                <div
                    className="flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-violet-500 via-purple-500 to-fuchsia-500 shadow-lg"
                    style={{ boxShadow: '0 6px 24px rgba(139, 92, 246, 0.45), inset 0 1px 0 rgba(255,255,255,0.25)' }}
                >
                    <span className="text-2xl font-bold text-white">A</span>
                </div>

                {/* Title + subtitle */}
                <div className="flex flex-col items-center gap-1.5 text-center">
                    <h2 className="text-base font-semibold text-zinc-50">Enable {appName} Live Context</h2>
                    <p className="text-[13px] leading-snug text-zinc-400">
                        QuickChat answers questions about whatever you're looking at — code, docs, errors, web pages. To read your focused window it needs
                        Accessibility access.
                    </p>
                </div>

                {/* Permission row */}
                <div className="w-full overflow-hidden rounded-xl border border-white/10 bg-white/5">
                    <div className="flex items-center gap-3 px-3 py-3">
                        <div
                            className="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg bg-blue-500/15"
                            style={{ boxShadow: 'inset 0 0 0 1px rgba(59,130,246,0.25)' }}
                        >
                            <Accessibility className="h-5 w-5 text-blue-400" />
                        </div>
                        <div className="flex flex-1 flex-col leading-tight">
                            <span className="text-sm font-medium text-zinc-100">Accessibility</span>
                            <span className="text-[11px] text-zinc-400">Lets {appName} read the focused window's text content.</span>
                        </div>
                        {granted ? (
                            <span className="flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-1 text-xs font-medium text-emerald-400">
                                <CheckCircle2 className="h-3.5 w-3.5" />
                                Done
                            </span>
                        ) : (
                            <button
                                ref={allowBtnRef}
                                onClick={handleAllow}
                                disabled={opening}
                                className={`rounded-full px-3.5 py-1.5 text-xs font-semibold transition-colors ${
                                    opening ? 'bg-blue-500/30 text-blue-200' : 'bg-blue-500 text-white hover:bg-blue-400'
                                }`}
                            >
                                {opening ? (
                                    <span className="flex items-center gap-1">
                                        <ExternalLink className="h-3 w-3" />
                                        Opening…
                                    </span>
                                ) : (
                                    'Allow'
                                )}
                            </button>
                        )}
                    </div>
                </div>

                {/* Footer actions */}
                <div className="flex w-full items-center justify-between text-[11px]">
                    <span className="text-zinc-500">{granted ? 'All set.' : 'Complete in System Settings.'}</span>
                    <button onClick={onDismiss} className="text-zinc-400 hover:text-zinc-200">
                        {granted ? 'Close' : 'Maybe later'}
                    </button>
                </div>
            </div>
        </div>
    );
}
