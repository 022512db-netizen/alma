import { useMemo } from 'react';
import type { CustomThemeBase30, CustomThemeBase16 } from '@/services/customThemesApiClient';
import { mapBase46ToCSS } from '@/themes/base46/mapping';
import type { Base46Theme } from '@/themes/base46/types';
import { cn } from '@/lib/utils';
import { isLightColor } from '@/themes/color-generator';

interface ThemePreviewProps {
    name: string;
    type: 'dark' | 'light';
    base30: CustomThemeBase30;
    base16: CustomThemeBase16;
    className?: string;
}

export function ThemePreview({ name, type, base30, base16, className }: ThemePreviewProps) {
    // Convert to Base46Theme format and get CSS variables
    const cssVariables = useMemo(() => {
        const theme: Base46Theme = {
            name,
            type,
            base_30: base30,
            base_16: base16,
        };
        return mapBase46ToCSS(theme);
    }, [name, type, base30, base16]);

    // Convert CSS variables to style object
    const previewStyle = useMemo(() => {
        const style: Record<string, string> = {};
        Object.entries(cssVariables).forEach(([key, value]) => {
            style[key] = value;
        });
        return style;
    }, [cssVariables]);

    return (
        <div
            className={cn('rounded-lg border overflow-hidden', className)}
            style={{
                ...previewStyle,
                backgroundColor: cssVariables['--background'],
                color: cssVariables['--foreground'],
            }}
        >
            {/* Title Bar */}
            <div
                className="flex items-center gap-2 px-3 py-2 border-b"
                style={{
                    backgroundColor: cssVariables['--sidebar'],
                    borderColor: cssVariables['--border'],
                }}
            >
                <div className="flex gap-1.5">
                    <div className="w-3 h-3 rounded-full bg-red-500/80" />
                    <div className="w-3 h-3 rounded-full bg-yellow-500/80" />
                    <div className="w-3 h-3 rounded-full bg-green-500/80" />
                </div>
                <span className="text-xs font-medium ml-2" style={{ color: cssVariables['--sidebar-foreground'] }}>
                    {name || 'Preview'}
                </span>
            </div>

            {/* Main Content */}
            <div className="flex h-48 mb-2">
                {/* Sidebar */}
                <div
                    className="w-24 shrink-0 border-r p-2"
                    style={{
                        backgroundColor: cssVariables['--sidebar'],
                        borderColor: cssVariables['--sidebar-border'],
                    }}
                >
                    <div className="space-y-1">
                        <div
                            className="px-2 py-1 rounded text-xs"
                            style={{
                                backgroundColor: cssVariables['--sidebar-accent'],
                                color: cssVariables['--sidebar-accent-foreground'],
                            }}
                        >
                            Selected Item
                        </div>
                        <div className="px-2 py-1 text-xs" style={{ color: cssVariables['--sidebar-foreground'] }}>
                            Menu Item 1
                        </div>
                        <div className="px-2 py-1 text-xs" style={{ color: cssVariables['--sidebar-foreground'] }}>
                            Menu Item 2
                        </div>
                    </div>
                </div>

                {/* Main Area */}
                <div className="flex-1 min-w-0 p-3 pb-4 overflow-hidden" style={{ backgroundColor: cssVariables['--background'] }}>
                    {/* Card */}
                    <div
                        className="rounded-md border p-3 mb-3"
                        style={{
                            backgroundColor: cssVariables['--card'],
                            borderColor: cssVariables['--border'],
                        }}
                    >
                        <div className="text-sm font-medium mb-1" style={{ color: cssVariables['--card-foreground'] }}>
                            Card Title
                        </div>
                        <div className="text-xs" style={{ color: cssVariables['--muted-foreground'] }}>
                            This is muted text content.
                        </div>
                    </div>

                    {/* Buttons */}
                    <div className="flex flex-wrap gap-2 mb-3">
                        <button
                            className="px-3 py-1 rounded text-xs"
                            style={{
                                backgroundColor: cssVariables['--primary'],
                                color: isLightColor(cssVariables['--primary']) ? '#000000' : '#ffffff',
                            }}
                        >
                            Primary
                        </button>
                        <button
                            className="px-3 py-1 rounded text-xs"
                            style={{
                                backgroundColor: cssVariables['--secondary'],
                                color: isLightColor(cssVariables['--secondary']) ? '#000000' : '#ffffff',
                            }}
                        >
                            Secondary
                        </button>
                        <button
                            className="px-3 py-1 rounded text-xs"
                            style={{
                                backgroundColor: cssVariables['--destructive'],
                                color: isLightColor(cssVariables['--destructive']) ? '#000000' : '#ffffff',
                            }}
                        >
                            Delete
                        </button>
                    </div>

                    {/* Syntax Preview */}
                    <div className="rounded text-xs font-mono p-2" style={{ backgroundColor: base16.base00 || base30.black }}>
                        <span style={{ color: base16.base0E || base30.purple }}>const </span>
                        <span style={{ color: base16.base08 || base30.red }}>message</span>
                        <span style={{ color: base16.base05 || base30.white }}> = </span>
                        <span style={{ color: base16.base0B || base30.green }}>"Hello"</span>
                        <span style={{ color: base16.base05 || base30.white }}>;</span>
                    </div>
                </div>
            </div>
        </div>
    );
}

// Compact preview for theme list
interface ThemePreviewCompactProps {
    type: 'dark' | 'light';
    base30: CustomThemeBase30;
    className?: string;
}

export function ThemePreviewCompact({ type, base30, className }: ThemePreviewCompactProps) {
    const cssVariables = useMemo(() => {
        const theme: Base46Theme = {
            name: 'preview',
            type,
            base_30: base30,
            base_16: {},
        };
        return mapBase46ToCSS(theme);
    }, [type, base30]);

    return (
        <div className={cn('flex gap-1', className)}>
            <div className="w-4 h-4 rounded-sm border border-border" style={{ backgroundColor: cssVariables['--background'] }} title="Background" />
            <div className="w-4 h-4 rounded-sm border border-border" style={{ backgroundColor: cssVariables['--primary'] }} title="Primary" />
            <div className="w-4 h-4 rounded-sm border border-border" style={{ backgroundColor: base30.green }} title="Accent" />
            <div className="w-4 h-4 rounded-sm border border-border" style={{ backgroundColor: base30.red }} title="Destructive" />
            <div className="w-4 h-4 rounded-sm border border-border" style={{ backgroundColor: base30.purple }} title="Purple" />
        </div>
    );
}
