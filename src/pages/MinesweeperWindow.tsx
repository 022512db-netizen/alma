import { useEffect, useRef } from 'react';
import { Minesweeper } from '@/components/win98/Minesweeper';
import { W98 } from '@/components/win98/minesweeperLevels';
import { MineAppIcon } from '@/components/win98/minesweeperSprites';

/**
 * Minesweeper's own OS window.
 *
 * It is a real BrowserWindow rather than a panel inside Alma, so it can be
 * dragged onto the desktop and left there — which is the only place a program
 * from 1998 belongs. The window is frameless and this page paints the 98 title
 * bar itself; dragging is -webkit-app-region, so the whole window moves with
 * the bar rather than a div moving inside a viewport.
 */

/** The square chrome buttons in the title bar. */
function TitleButton({ label, onClick, disabled, children }: { label: string; onClick?: () => void; disabled?: boolean; children: React.ReactNode }) {
    return (
        <button
            type="button"
            aria-label={label}
            onClick={onClick}
            disabled={disabled}
            style={{
                width: 16,
                height: 14,
                border: 0,
                padding: 0,
                background: W98.surface,
                boxShadow: W98.raised,
                display: 'grid',
                placeItems: 'center',
                cursor: 'default',
            }}
        >
            {children}
        </button>
    );
}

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
                padding: 2,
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
                        fontSize: 12,
                        fontWeight: 700,
                        padding: '1px 2px 1px 3px',
                        // The whole bar is the drag handle for the real window.
                        WebkitAppRegion: 'drag',
                    } as React.CSSProperties
                }
            >
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    {/* The program's icon, where a program's icon goes. */}
                    <MineAppIcon size={15} />
                    Minesweeper
                </span>
                <span style={{ display: 'inline-flex', gap: 2, WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <TitleButton label="minimize" onClick={() => window.minesweeperWindow?.minimize()}>
                        <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true">
                            <rect x="1" y="5.5" width="6" height="1.6" fill="#000" />
                        </svg>
                    </TitleButton>
                    {/* Maximise is drawn disabled: the board is a fixed size, which
                        is exactly why the original greys it out too. */}
                    <TitleButton label="maximize" disabled>
                        <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true">
                            <rect x="0.5" y="0.5" width="7" height="7" fill="none" stroke="#808080" strokeWidth="1" />
                            <rect x="0.5" y="0.5" width="7" height="2" fill="#808080" />
                        </svg>
                    </TitleButton>
                    <TitleButton label="close" onClick={() => window.minesweeperWindow?.close()}>
                        <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true">
                            <path d="M1 1 L7 7 M7 1 L1 7" stroke="#000" strokeWidth="1.4" />
                        </svg>
                    </TitleButton>
                </span>
            </div>

            <Minesweeper />
        </div>
    );
}
