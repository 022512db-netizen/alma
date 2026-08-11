import { useCallback, useEffect, useState } from 'react';
import type { MinesweeperLevel } from './minesweeperLevels';

/** Best times, kept out of the dialog file so it can hold only components. */

export type BestTime = { seconds: number; name: string };
export type BestTimes = Record<MinesweeperLevel, BestTime>;

const STORE_KEY = 'alma-minesweeper-best-times';
/** 999 is the counter's ceiling, so it reads as "nobody has done this yet". */
const NO_TIME: BestTime = { seconds: 999, name: 'Anonymous' };
const EMPTY: BestTimes = { beginner: NO_TIME, intermediate: NO_TIME, expert: NO_TIME };

export function useBestTimes() {
    const [times, setTimes] = useState<BestTimes>(EMPTY);

    useEffect(() => {
        try {
            const raw = localStorage.getItem(STORE_KEY);
            if (raw) setTimes({ ...EMPTY, ...(JSON.parse(raw) as Partial<BestTimes>) });
        } catch {
            // A corrupt entry is not worth losing the game over.
        }
        // The scores window is a separate renderer writing the same key, so
        // the game picks up a reset without being reopened.
        const onStorage = (e: StorageEvent) => {
            if (e.key !== STORE_KEY) return;
            try {
                setTimes(e.newValue ? { ...EMPTY, ...(JSON.parse(e.newValue) as Partial<BestTimes>) } : EMPTY);
            } catch {
                setTimes(EMPTY);
            }
        };
        window.addEventListener('storage', onStorage);
        return () => window.removeEventListener('storage', onStorage);
    }, []);

    const persist = useCallback((next: BestTimes) => {
        setTimes(next);
        try {
            localStorage.setItem(STORE_KEY, JSON.stringify(next));
        } catch {
            // Private mode, quota — the game still plays.
        }
    }, []);

    const record = useCallback((level: MinesweeperLevel, seconds: number, name: string) => persist({ ...times, [level]: { seconds, name } }), [persist, times]);

    const isRecord = useCallback((level: MinesweeperLevel, seconds: number) => seconds < times[level].seconds, [times]);

    const reset = useCallback(() => persist(EMPTY), [persist]);

    return { times, record, isRecord, reset };
}
