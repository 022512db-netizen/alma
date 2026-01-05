import { usePluginStatusBar, type StatusBarItemState } from '@/hooks/usePluginStatusBar';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';

function StatusBarItem({ item }: { item: StatusBarItemState }) {
    const handleClick = () => {
        if (item.command) {
            window.pluginStatusBar.executeCommand(item.pluginId, item.command);
        }
    };

    const content = (
        <span
            className={`px-1.5 py-0.5 text-muted-foreground/60 hover:text-muted-foreground transition-colors whitespace-nowrap ${
                item.command ? 'cursor-pointer' : 'cursor-default'
            }`}
            onClick={handleClick}
        >
            {item.text}
        </span>
    );

    if (item.tooltip) {
        return (
            <Tooltip>
                <TooltipTrigger asChild>{content}</TooltipTrigger>
                <TooltipContent side="top" className="max-w-xs whitespace-pre-wrap text-xs">
                    {item.tooltip}
                </TooltipContent>
            </Tooltip>
        );
    }

    return content;
}

/**
 * Inline version of the status bar that can be placed in toolbars
 */
export function PluginStatusBarInline() {
    const { items, hasItems } = usePluginStatusBar();

    if (!hasItems) {
        return null;
    }

    return (
        <div className="flex items-center gap-1 text-[11px] select-none">
            {items.map(item => (
                <StatusBarItem key={item.id} item={item} />
            ))}
        </div>
    );
}

/**
 * Floating version (legacy, kept for compatibility)
 */
export function PluginStatusBar() {
    const { leftItems, rightItems, hasItems } = usePluginStatusBar();

    if (!hasItems) {
        return null;
    }

    return (
        <div className="fixed bottom-32 right-6 z-50 flex items-center gap-1.5 px-2.5 py-1 bg-muted/80 backdrop-blur-sm border border-border/50 rounded-md shadow-sm text-[11px] text-muted-foreground select-none opacity-60 hover:opacity-100 transition-opacity">
            {leftItems.map(item => (
                <StatusBarItem key={item.id} item={item} />
            ))}
            {leftItems.length > 0 && rightItems.length > 0 && <div className="w-px h-3 bg-border/50" />}
            {rightItems.map(item => (
                <StatusBarItem key={item.id} item={item} />
            ))}
        </div>
    );
}
