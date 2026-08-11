import { useEffect, useRef } from 'react';
import { NewRecordDialog } from '@/components/win98/minesweeperDialogs';
import { W98, type MinesweeperLevel } from '@/components/win98/minesweeperLevels';
import { useBestTimes } from '@/components/win98/minesweeperScores';

/**
 * The Congratulations prompt, in its own window.
 *
 * Drawn inside the game window it was clipped by an edge 166px away — the same
 * reason Help and Best Times are their own windows. The level and time arrive
 * in the hash, because this window is opened by the main process, not routed
 * to from another page.
 */
export function MinesweeperRecordWindow() {
    const { record } = useBestTimes();
    const rootRef = useRef<HTMLDivElement>(null);

    const params = new URLSearchParams(window.location.hash.split('?')[1] ?? '');
    const level = (params.get('level') ?? 'beginner') as MinesweeperLevel;
    const seconds = Number(params.get('seconds') ?? '0');

    useEffect(() => {
        document.body.style.background = W98.surface;
        document.body.style.margin = '0';
        document.body.style.fontFamily = 'Tahoma, "MS Sans Serif", Arial, sans-serif';
        document.body.style.overflow = 'hidden';

        const el = rootRef.current;
        if (!el) return;
        const fit = () => window.minesweeperWindow?.resizeRecord(el.scrollWidth, el.scrollHeight);
        fit();
        const observer = new ResizeObserver(fit);
        observer.observe(el);
        return () => observer.disconnect();
    }, []);

    return (
        <div ref={rootRef} style={{ width: 'fit-content' }}>
            <NewRecordDialog
                standalone
                level={level}
                onSubmit={name => {
                    record(level, seconds, name);
                    // The list is what you want to see next, exactly as it did.
                    window.minesweeperWindow?.openScores();
                    window.minesweeperWindow?.closeRecord();
                }}
            />
        </div>
    );
}
