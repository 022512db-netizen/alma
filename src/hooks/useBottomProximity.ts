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

interface RevealBridge {
    startRevealTracking?: (workspaceId: string, bandPx: number) => Promise<{ success: boolean; error?: string }>;
    stopRevealTracking?: (workspaceId: string) => Promise<{ success: boolean }>;
    onRevealChange?: (callback: (nearBottom: boolean) => void) => () => void;
}

function bridge(): RevealBridge | undefined {
    return (window as unknown as { almaIab?: RevealBridge }).almaIab;
}

export function useBottomProximity(
    enabled: boolean,
    bandPx: number,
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

    // Chrome side: ordinary pointer moves in this renderer.
    useEffect(() => {
        if (!enabled) {
            setNearChrome(false);
            return;
        }
        const onMove = (e: PointerEvent) => {
            const host = hostRef?.current;
            const target = e.target;
            if (host && target instanceof Node && host.contains(target)) {
                setNearChrome(true);
                return;
            }
            setNearChrome(window.innerHeight - e.clientY <= bandRef.current);
        };
        const onLeave = () => setNearChrome(false);
        window.addEventListener('pointermove', onMove, { passive: true });
        window.addEventListener('pointerleave', onLeave);
        window.addEventListener('blur', onLeave);
        return () => {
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
        const off = iab.onRevealChange(setNearPage);
        void iab.startRevealTracking(workspaceId, bandPx);
        return () => {
            off();
            setNearPage(false);
            void iab.stopRevealTracking?.(workspaceId);
        };
    }, [enabled, workspaceId, bandPx]);

    return enabled && (nearChrome || nearPage);
}
