import { useEffect, useRef } from 'react';
import { Minesweeper } from '@/components/win98/Minesweeper';
import { W98 } from '@/components/win98/minesweeperLevels';
import { MineIcon } from '@/components/win98/minesweeperSprites';

/**
 * Minesweeper's own OS window.
 *
 * It is a real BrowserWindow rather than a panel inside Alma, so it can be
 * dragged onto the desktop and left there — which is the only place a program
 * from 1998 belongs. The window is frameless and this page paints the 98 title
 * bar itself; dragging is -webkit-app-region, so the whole window moves with
 * the bar rather than a div moving inside a viewport.
 */

export function MinesweeperWindow() {
    const rootRef = useRef<HTMLDivElement>(null);

    /**
     * The window is sized from what the page actually renders, not from board
     * maths. Computing it from columns × 16 plus a guess at the chrome got the
     * width wrong on the first try — the difficulty row is wider than a
     * beginner board, so two of its three buttons were cut off by the window
     * edge. Measuring cannot be wrong about that, and it also survives a
     * different font or platform metrics.
     */
    useEffect(() => {
        document.body.style.background = '#c0c0c0';
        document.body.style.overflow = 'hidden';
        document.body.style.margin = '0';

        const el = rootRef.current;
        if (!el) return;
        const fit = () => window.minesweeperWindow?.resize(el.scrollWidth, el.scrollHeight);
        fit();
        const observer = new ResizeObserver(fit);
        observer.observe(el);
        return () => observer.disconnect();
    }, []);

    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') window.minesweeperWindow?.close();
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, []);

    return (
        <div
            ref={rootRef}
            style={{
                background: W98.surface,
                padding: 3,
                width: 'fit-content',
                fontFamily: 'Tahoma, "MS Sans Serif", Arial, sans-serif',
                boxShadow: W98.raised,
                boxSizing: 'border-box',
            }}
        >
            <div
                style={
                    {
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        background: W98.navy,
                        color: '#fff',
                        fontSize: 11,
                        fontWeight: 700,
                        padding: '2px 2px 2px 4px',
                        // The whole bar is the drag handle for the real window.
                        WebkitAppRegion: 'drag',
                    } as React.CSSProperties
                }
            >
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    {/* The program's icon, where a program's icon goes. */}
                    <span
                        style={{
                            display: 'grid',
                            placeItems: 'center',
                            width: 14,
                            height: 14,
                            background: W98.surface,
                            boxShadow: 'inset -1px -1px 0 #808080, inset 1px 1px 0 #fff',
                        }}
                    >
                        <MineIcon size={11} />
                    </span>
                    Minesweeper
                </span>
                <button
                    type="button"
                    aria-label="Close"
                    onClick={() => window.minesweeperWindow?.close()}
                    style={
                        {
                            width: 16,
                            height: 14,
                            border: 0,
                            background: W98.surface,
                            boxShadow: W98.raised,
                            color: '#000',
                            fontSize: 9,
                            lineHeight: '12px',
                            fontWeight: 700,
                            cursor: 'pointer',
                            padding: 0,
                            // Buttons must opt out, or the drag region swallows the click.
                            WebkitAppRegion: 'no-drag',
                        } as React.CSSProperties
                    }
                >
                    ✕
                </button>
            </div>
            <Minesweeper />
        </div>
    );
}
