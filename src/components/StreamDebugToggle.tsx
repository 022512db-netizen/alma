import { memo, useCallback } from 'react';
import { Bug } from 'lucide-react';
import { Action } from '@/components/ai-elements/actions';
import { cn } from '@/lib/utils';
import { useStreamDebugEnabled, setStreamDebugEnabled, getStreamDebugEnabled } from '@/hooks/useStreamDebugEnabled';

/** Toggle button — only rendered in development mode */
export const StreamDebugToggle = memo(function StreamDebugToggle() {
    const enabled = useStreamDebugEnabled();

    const handleClick = useCallback(() => {
        setStreamDebugEnabled(!getStreamDebugEnabled());
    }, []);

    if (process.env.NODE_ENV !== 'development') return null;

    return (
        <Action
            tooltip={enabled ? 'Hide stream debug' : 'Show stream debug'}
            label="Stream Debug"
            onClick={handleClick}
            className={cn(enabled ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            <Bug className="size-4" />
        </Action>
    );
});
