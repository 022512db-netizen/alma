import { useEffect } from 'react';
import { BestTimesDialog } from '@/components/win98/minesweeperDialogs';
import { W98 } from '@/components/win98/minesweeperLevels';
import { useBestTimes } from '@/components/win98/minesweeperScores';

/** Best Times in its own window, like Help — the game window is too small to
 *  hold a dialog, and these were always separate windows. */
export function MinesweeperScoresWindow() {
    const { times, reset } = useBestTimes();

    useEffect(() => {
        document.body.style.background = W98.surface;
        document.body.style.margin = '0';
        // The game window sets this on its root; these windows are their own pages.
        document.body.style.fontFamily = 'Tahoma, "MS Sans Serif", Arial, sans-serif';
        document.body.style.overflow = 'hidden';
    }, []);

    return <BestTimesDialog standalone times={times} onReset={reset} onClose={() => window.minesweeperWindow?.closeScores()} />;
}
