import { useEffect, useRef } from 'react';
import { HelpWindow } from '@/components/win98/minesweeperDialogs';
import { W98 } from '@/components/win98/minesweeperLevels';

/**
 * The help file, in its own window.
 *
 * It was drawn inside the game window, which is 166px wide — the contents list
 * and the topic pane had nowhere to go and were simply cut off by the window
 * edge. Help was a separate window in the original for the same reason.
 */
export function MinesweeperHelpWindow() {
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
        const fit = () => window.minesweeperWindow?.resizeHelp(el.scrollWidth, el.scrollHeight);
        fit();
        const observer = new ResizeObserver(fit);
        observer.observe(el);
        return () => observer.disconnect();
    }, []);

    return (
        <div ref={rootRef} style={{ width: 'fit-content' }}>
            <HelpWindow standalone onClose={() => window.minesweeperWindow?.closeHelp()} />
        </div>
    );
}
