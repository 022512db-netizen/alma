import { useRef, useState } from 'react';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';

/**
 * A file path on one line. When it does not fit, the start is elided
 * ("…/plugins/openai-codex-auth"): the end is what tells two paths apart.
 * The full path shows on hover, in our own tooltip: the native `title`
 * tooltip is unreliable in Electron on macOS (it only appears when the window
 * is key and after the pointer rests, and often not again until it leaves the
 * window), so it showed "sometimes".
 */
export function PathChip({ path, className }: { path: string; className?: string }) {
    const ref = useRef<HTMLElement>(null);
    const [open, setOpen] = useState(false);

    // Only offer the tooltip when the chip is actually elided; a path that fits
    // is already fully visible.
    const handleOpenChange = (next: boolean) => {
        const el = ref.current;
        setOpen(next && !!el && el.scrollWidth > el.clientWidth + 1);
    };

    return (
        <Tooltip open={open} onOpenChange={handleOpenChange} delayDuration={300}>
            <TooltipTrigger asChild>
                <code ref={ref} dir="rtl" className={cn('truncate text-left text-xs bg-muted px-1.5 py-0.5 rounded', className)}>
                    <bdi dir="ltr">{path}</bdi>
                </code>
            </TooltipTrigger>
            {/* Chips sit at the right edge of their rows: anchor to the chip's end
                so the tooltip grows leftward and stays inside the window. */}
            <TooltipContent
                side="top"
                align="end"
                collisionPadding={12}
                className="max-w-[min(560px,calc(100vw-48px))] font-mono text-wrap [overflow-wrap:anywhere]"
            >
                {path}
            </TooltipContent>
        </Tooltip>
    );
}
