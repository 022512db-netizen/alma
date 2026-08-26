/**
 * Is the pointer near the bottom of the window?
 *
 * Two sources, because the bottom of the window is split between two processes.
 * Over app chrome the renderer sees pointer moves itself. Over the preview the
 * page is a separate WebContents and those moves never arrive here at all — the
 * main process watches for them in the page and reports the crossings (see
 * `iab:start-reveal`). A reveal that only worked over chrome would fail exactly
 * where it is needed: while the user is looking at the page.
 *
 * Either source claiming proximity is enough. Neither can see the other's
 * territory, so a disagreement is two answers about two places, not a conflict.
 */
import { useEffect, useRef, useState, type RefObject } from 'react';
import { pointerInRevealZone } from '@/components/artifacts/dockGeometry';

interface RevealBridge {
    startRevealTracking?: (workspaceId: string, bandPx: number, zoneWidthPx?: number) => Promise<{ success: boolean; error?: string }>;
    stopRevealTracking?: (workspaceId: string) => Promise<{ success: boolean }>;
    onRevealChange?: (callback: (nearBottom: boolean) => void) => () => void;
}

/** How long a chrome-side "near" claim stands without a fresh pointer move. */
const STALE_AFTER_MS = 700;

function bridge(): RevealBridge | undefined {
    return (window as unknown as { almaIab?: RevealBridge }).almaIab;
}

export function useBottomProximity(
    enabled: boolean,
    bandPx: number,
    /** The composer's neighbourhood, in window coordinates. */
    zone: { centerX: number; width: number },
    workspaceId?: string | null,
    /**
     * The floating surface itself. The pointer standing ON it counts as near
     * however far from the bottom edge it has climbed — otherwise reaching for
     * the composer is what makes the composer leave.
     */
    hostRef?: RefObject<HTMLElement | null>
): boolean {
    const [nearChrome, setNearChrome] = useState(false);
    const [nearPage, setNearPage] = useState(false);
    // Read inside the listener so changing the band never re-attaches it.
    const bandRef = useRef(bandPx);
    bandRef.current = bandPx;
    const zoneRef = useRef(zone);
    zoneRef.current = zone;

    // Chrome side: ordinary pointer moves in this renderer.
    useEffect(() => {
        if (!enabled) {
            setNearChrome(false);
            return;
        }
        const onMove = (e: PointerEvent) => {
            lastMove = performance.now();
            const host = hostRef?.current;
            const target = e.target;
            if (host && target instanceof Node && host.contains(target)) {
                setNearChrome(true);
                return;
            }
            setNearChrome(
                pointerInRevealZone({
                    x: e.clientX,
                    y: e.clientY,
                    viewportHeight: window.innerHeight,
                    centerX: zoneRef.current.centerX,
                    width: zoneRef.current.width,
                    band: bandRef.current,
                })
            );
        };
        const onLeave = () => setNearChrome(false);

        // A "near" claim from this side is only ever refreshed by pointermove,
        // and moves stop arriving the instant the pointer crosses into anything
        // that swallows them — a webview, an embedded terminal. The claim then
        // stands forever with nothing able to contradict it. So it expires,
        // unless the surface can still see the pointer on itself: :hover is
        // true without any event needing to arrive, which is exactly the case
        // a plain timeout would get wrong (a pointer resting ON the tab).
        let lastMove = 0;
        const expire = window.setInterval(() => {
            if (performance.now() - lastMove < STALE_AFTER_MS) return;
            const host = hostRef?.current;
            if (host?.matches(':hover')) return;
            setNearChrome(false);
        }, STALE_AFTER_MS);

        window.addEventListener('pointermove', onMove, { passive: true });
        window.addEventListener('pointerleave', onLeave);
        window.addEventListener('blur', onLeave);
        return () => {
            window.clearInterval(expire);
            window.removeEventListener('pointermove', onMove);
            window.removeEventListener('pointerleave', onLeave);
            window.removeEventListener('blur', onLeave);
        };
    }, [enabled, hostRef]);

    // Page side: the guest page reports its own crossings.
    useEffect(() => {
        const iab = bridge();
        if (!enabled || !workspaceId || !iab?.startRevealTracking || !iab.onRevealChange) {
            setNearPage(false);
            return;
        }
        // Any report at all proves the pointer is IN the page — and the moment
        // it goes there the renderer stops seeing moves entirely, so whatever
        // `nearChrome` held becomes a value nothing can ever correct. Left
        // alone it wins the OR forever and the composer never tucks itself
        // away again. A page report retires it.
        const off = iab.onRevealChange(near => {
            setNearPage(near);
            setNearChrome(false);
        });
        // The page's viewport IS the preview area, and the composer is centred
        // over it — so "centred, this wide" carries across without the page
        // needing to know anything about window coordinates.
        void iab.startRevealTracking(workspaceId, bandPx, zone.width);
        return () => {
            off();
            setNearPage(false);
            void iab.stopRevealTracking?.(workspaceId);
        };
    }, [enabled, workspaceId, bandPx, zone.width]);

    return enabled && (nearChrome || nearPage);
}
