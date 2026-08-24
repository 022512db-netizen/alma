import { useEffect, useRef, useState } from 'react';
import { cn } from '@/lib/utils';
import { attachLiquidOrb, LIQUID_ORB_PARAMS, type AttachResult } from '@/lib/orb/liquidOrbRenderer';

/**
 * The liquid-glass orb, rendered on WebGPU.
 *
 * NOT WIRED TO ANY LOADING STATE RIGHT NOW — kept deliberately. It shipped
 * briefly on `followingThread` and was reverted for fit, not for faults; it
 * works, and it is here for a future use. Do not delete it as dead code.
 * `loading-orb.tsx` carries the one-liner that puts it back on a kind.
 *
 * `fallback` is not optional in spirit: this is a loading indicator, so a
 * machine without WebGPU (or one whose device is lost, or a user who asked for
 * reduced motion) must still see *something* moving. The component renders the
 * fallback until the GPU path has actually drawn, so there is never a blank
 * hole where the wait indicator should be.
 */
export function LiquidOrb({
    size,
    className,
    label,
    fallback,
}: {
    /** CSS px; the canvas backs it at up to 2× for crispness. */
    size: number;
    className?: string;
    label?: string;
    fallback: React.ReactNode;
}) {
    const canvasRef = useRef<HTMLCanvasElement | null>(null);
    const [active, setActive] = useState(false);

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        // Reduced motion keeps the calmer particle orb rather than a frozen
        // frame of a liquid one — a still chrome ball reads as a broken image.
        if (typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return;

        let handle: AttachResult | null = null;
        let cancelled = false;
        let observer: IntersectionObserver | null = null;

        void attachLiquidOrb(canvas, LIQUID_ORB_PARAMS).then(result => {
            if (cancelled) {
                result?.dispose();
                return;
            }
            if (!result) return; // no WebGPU — the fallback stays on screen
            handle = result;
            setActive(true);
            // Off-screen orbs (a long activity rail) stop drawing without
            // being torn down, so scrolling back is instant.
            observer = new IntersectionObserver(entries => {
                for (const entry of entries) result.setVisible(entry.isIntersecting);
            });
            observer.observe(canvas);
        });

        return () => {
            cancelled = true;
            observer?.disconnect();
            handle?.dispose();
        };
    }, []);

    return (
        <span className={cn('relative inline-block shrink-0 align-middle', className)} style={{ width: size, height: size }} role="status" aria-label={label}>
            <canvas ref={canvasRef} className={cn('block size-full', !active && 'invisible')} aria-hidden="true" />
            {!active && <span className="absolute inset-0 flex items-center justify-center">{fallback}</span>}
        </span>
    );
}
