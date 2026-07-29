import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { cn } from '@/lib/utils';
import { MoreMenuContent } from '@/components/MoreMenuContent';

const SHADOW_PAD_TOP = 16;
const SHADOW_PAD_X = 16;
const SHADOW_PAD_BOTTOM = 13;
const BUBBLE_BOX_SHADOW = '0 3px 10px rgba(0, 0, 0, 0.32), 0 1px 3px rgba(0, 0, 0, 0.2)';
const ARROW_HEIGHT = 8;
const ARROW_WIDTH = 16;

interface AnchorPayload {
    arrowOffsetX: number;
    showExternalThreads: boolean;
}

export function MoreMenuWindow() {
    const bubbleRef = useRef<HTMLDivElement>(null);
    const [arrowOffsetX, setArrowOffsetX] = useState(120);
    const [showExternalThreads, setShowExternalThreads] = useState(false);
    const [visible, setVisible] = useState(false);

    useEffect(() => {
        const off = window.moreMenu.onSetAnchor((data: AnchorPayload) => {
            setArrowOffsetX(data.arrowOffsetX);
            setShowExternalThreads(!!data.showExternalThreads);
            setVisible(true);
        });
        const offHide = window.moreMenu.onHide(() => setVisible(false));
        return () => {
            off();
            offHide();
        };
    }, []);

    useEffect(() => {
        const onBlur = () => window.moreMenu.close();
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') window.moreMenu.close();
        };
        window.addEventListener('blur', onBlur);
        window.addEventListener('keydown', onKey);
        return () => {
            window.removeEventListener('blur', onBlur);
            window.removeEventListener('keydown', onKey);
        };
    }, []);

    useLayoutEffect(() => {
        const el = bubbleRef.current;
        if (!el) return;
        const report = () => {
            const r = el.getBoundingClientRect();
            const w = Math.ceil(r.width) + SHADOW_PAD_X * 2;
            const h = Math.ceil(r.height) + SHADOW_PAD_TOP + SHADOW_PAD_BOTTOM;
            window.moreMenu.reportSize(w, h);
        };
        report();
        const ro = new ResizeObserver(report);
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    const close = () => window.moreMenu.close();

    return (
        <div className="h-screen w-screen bg-transparent select-none overflow-hidden" style={{ pointerEvents: 'none' }}>
            <div
                className={cn(
                    'absolute left-1/2 -translate-x-1/2 transition-all duration-150 ease-out',
                    visible ? 'opacity-100 translate-y-0' : 'opacity-0 -translate-y-1'
                )}
                style={{ top: SHADOW_PAD_TOP, pointerEvents: 'auto' }}
                onMouseEnter={() => window.moreMenu.cancelClose()}
                onMouseLeave={() => window.moreMenu.scheduleClose()}
            >
                <div
                    ref={bubbleRef}
                    className="more-menu-bubble relative bg-popover text-popover-foreground border border-border/60 rounded-lg p-1 pb-2 flex flex-col gap-1"
                    style={{ minWidth: 200, maxWidth: 260, boxShadow: BUBBLE_BOX_SHADOW }}
                >
                    <MoreMenuContent showExternalThreads={showExternalThreads} onToggleExternalThreads={setShowExternalThreads} onClose={close} />

                    <svg
                        aria-hidden
                        width={ARROW_WIDTH}
                        height={ARROW_HEIGHT}
                        viewBox={`0 0 ${ARROW_WIDTH} ${ARROW_HEIGHT}`}
                        className="more-menu-arrow absolute"
                        style={{
                            left: Math.max(8, arrowOffsetX - SHADOW_PAD_X - ARROW_WIDTH / 2),
                            bottom: -ARROW_HEIGHT + 1,
                            filter: 'drop-shadow(0 1px 0 var(--border))',
                        }}
                    >
                        <path d={`M0 0 L${ARROW_WIDTH / 2} ${ARROW_HEIGHT} L${ARROW_WIDTH} 0 Z`} fill="var(--popover)" />
                    </svg>
                </div>
            </div>
        </div>
    );
}
