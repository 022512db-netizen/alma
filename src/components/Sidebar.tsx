import * as React from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { cn } from '@/lib/utils';

interface SidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    minWidth?: number;
    maxWidth?: number;
}

interface SidebarItem {
    id: string;
    label: string;
    icon?: React.ReactNode;
    onClick?: () => void;
    active?: boolean;
}

const sampleItems: SidebarItem[] = [
    { id: 'home', label: 'Home', active: true },
    { id: 'projects', label: 'Projects' },
    { id: 'tasks', label: 'Tasks' },
    { id: 'settings', label: 'Settings' },
];

export function Sidebar({ className, collapsed = false, width = 256, onWidthChange, minWidth = 200, maxWidth = 400 }: SidebarProps) {
    const [items] = React.useState<SidebarItem[]>(sampleItems);
    const [isResizing, setIsResizing] = React.useState(false);
    const [startX, setStartX] = React.useState(0);
    const [startWidth, setStartWidth] = React.useState(0);
    const sidebarRef = React.useRef<HTMLDivElement>(null);

    const handleMouseDown = React.useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsResizing(true);
            setStartX(e.clientX);
            setStartWidth(width);
        },
        [width]
    );

    React.useEffect(() => {
        const handleMouseMove = (e: MouseEvent) => {
            if (!isResizing || collapsed) return;

            const deltaX = e.clientX - startX;
            const newWidth = startWidth + deltaX;
            const constrainedWidth = Math.max(minWidth, Math.min(maxWidth, newWidth));

            if (onWidthChange) {
                onWidthChange(constrainedWidth);
            }
        };

        const handleMouseUp = () => {
            setIsResizing(false);
        };

        if (isResizing) {
            document.addEventListener('mousemove', handleMouseMove);
            document.addEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = 'col-resize';
            document.body.style.userSelect = 'none';
        }

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = '';
            document.body.style.userSelect = '';
        };
    }, [isResizing, collapsed, minWidth, maxWidth, onWidthChange, startX, startWidth]);

    const sidebarStyle = { width };

    return (
        <div
            ref={sidebarRef}
            className={cn(
                'm-2 bg-background/95 backdrop-blur-sm rounded-[14px] shadow-lg flex flex-col relative overflow-hidden h-[calc(100vh-1rem)]',
                'border border-white/30',
                'before:absolute before:inset-0 before:rounded-[14px] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none',
                'after:absolute after:top-0 after:left-0 after:w-[1px] after:h-full after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none',
                'transition-opacity duration-500 ease-in-out',
                !isResizing && !collapsed && 'transition-all duration-300',
                collapsed && 'opacity-0 pointer-events-none',
                className
            )}
            style={sidebarStyle}
        >
            <div className="h-12 flex items-center bg-transparent relative z-10" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}></div>

            <div className="flex-1 p-2 space-y-1 relative z-10">
                {items.map(item => (
                    <Button
                        key={item.id}
                        variant={item.active ? 'secondary' : 'ghost'}
                        className={cn('w-full justify-start h-10', collapsed && 'justify-center px-0')}
                        onClick={item.onClick}
                    >
                        {item.icon && <span className="shrink-0">{item.icon}</span>}
                        {!collapsed && <span className="ml-2 truncate">{item.label}</span>}
                    </Button>
                ))}
            </div>

            {!collapsed && (
                <Card className="m-2 mt-auto relative z-10">
                    <CardHeader className="pb-2">
                        <CardTitle className="text-sm">Quick Info</CardTitle>
                    </CardHeader>
                    <CardContent className="text-xs text-muted-foreground">Welcome to the sidebar!</CardContent>
                </Card>
            )}

            {!collapsed && (
                <div
                    className={cn(
                        'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                        isResizing && 'bg-border'
                    )}
                    onMouseDown={handleMouseDown}
                />
            )}
        </div>
    );
}
