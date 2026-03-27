import { memo, useCallback } from 'react';
import { MousePointerClick } from 'lucide-react';
import { Action } from '@/components/ai-elements/actions';
import { cn } from '@/lib/utils';
import { useScrollDebugEnabled, setScrollDebugEnabled, getScrollDebugEnabled } from '@/hooks/useScrollDebugEnabled';

/** Toggle button for scroll debug overlay — only rendered in development mode */
export const ScrollDebugToggle = memo(function ScrollDebugToggle() {
    const enabled = useScrollDebugEnabled();

    const handleClick = useCallback(() => {
        setScrollDebugEnabled(!getScrollDebugEnabled());
    }, []);

    if (process.env.NODE_ENV !== 'development') return null;

    return (
        <Action
            tooltip={enabled ? 'Hide scroll debug' : 'Show scroll debug'}
            label="Scroll Debug"
            onClick={handleClick}
            className={cn(enabled ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            <MousePointerClick className="size-4" />
        </Action>
    );
});
