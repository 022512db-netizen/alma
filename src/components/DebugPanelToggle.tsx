import { memo, useCallback } from 'react';
import { Bug } from 'lucide-react';
import { Action } from '@/components/ai-elements/actions';
import { cn } from '@/lib/utils';
import { useDebugPanelState, toggleDebugPanel } from '@/hooks/useDebugPanelState';

/** Toggle button for the unified debug panel — only rendered in development mode */
export const DebugPanelToggle = memo(function DebugPanelToggle() {
    const { visible } = useDebugPanelState();

    const handleClick = useCallback(() => {
        toggleDebugPanel();
    }, []);

    if (process.env.NODE_ENV !== 'development') return null;

    return (
        <Action
            tooltip={visible ? 'Hide debug panel' : 'Show debug panel'}
            label="Debug"
            onClick={handleClick}
            className={cn(visible ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            <Bug className="size-4" />
        </Action>
    );
});
