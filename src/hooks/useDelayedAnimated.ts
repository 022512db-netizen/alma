import { useEffect, useState } from 'react';

// Keep `animated` true for an extra tail after streaming ends so the last words
// can finish their fade-in. Ported from @lobehub/ui (MIT).
export function useDelayedAnimated(animated: boolean, tailMs = 1000): boolean {
    const [delayed, setDelayed] = useState(animated);

    useEffect(() => {
        if (animated) {
            setDelayed(true);
            return;
        }
        const t = setTimeout(() => setDelayed(false), tailMs);
        return () => clearTimeout(t);
    }, [animated, tailMs]);

    return delayed;
}
