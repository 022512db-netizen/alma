import { useEffect, useRef } from 'react';
import { BestTimesDialog } from '@/components/win98/minesweeperDialogs';
import { W98 } from '@/components/win98/minesweeperLevels';
import { useBestTimes } from '@/components/win98/minesweeperScores';

/** Best Times in its own window, like Help — the game window is too small to
 *  hold a dialog, and these were always separate windows. */
export function MinesweeperScoresWindow() {
    const { times, reset } = useBestTimes();

    const rootRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        document.body.style.background = W98.surface;
        document.body.style.margin = '0';
        // The game window sets this on its root; these windows are their own pages.
        document.body.style.fontFamily = 'Tahoma, "MS Sans Serif", Arial, sans-serif';
        document.body.style.overflow = 'hidden';

        // Fixed window sizes were a guess and left a slab of empty silver below
        // the content. Measure what renders and size the window to it.
        const el = rootRef.current;
        if (!el) return;
        const fit = () => window.minesweeperWindow?.resizeScores(el.scrollWidth, el.scrollHeight);
        fit();
        const observer = new ResizeObserver(fit);
        observer.observe(el);
        return () => observer.disconnect();
    }, []);

    return (
        <div ref={rootRef} style={{ width: 'fit-content' }}>
            <BestTimesDialog standalone times={times} onReset={reset} onClose={() => window.minesweeperWindow?.closeScores()} />
        </div>
    );
}
