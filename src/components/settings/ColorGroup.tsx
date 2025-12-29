import { InlineColorInput } from '@/components/ui/color-picker';
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { useState } from 'react';
import { cn } from '@/lib/utils';
import type { ColorItem } from './color-groups-config';

interface ColorGroupProps {
    title: string;
    description?: string;
    colors: ColorItem[];
    values: Record<string, string>;
    onChange: (key: string, value: string) => void;
    defaultExpanded?: boolean;
    disabled?: boolean;
}

export function ColorGroup({ title, description, colors, values, onChange, defaultExpanded = true, disabled }: ColorGroupProps) {
    const [expanded, setExpanded] = useState(defaultExpanded);

    return (
        <Card className="border-muted">
            <CardHeader className={cn('cursor-pointer py-3 px-4', 'hover:bg-muted/50')} onClick={() => setExpanded(!expanded)}>
                <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                        {expanded ? <ChevronDown className="h-4 w-4 text-muted-foreground" /> : <ChevronRight className="h-4 w-4 text-muted-foreground" />}
                        <CardTitle className="text-sm font-medium">{title}</CardTitle>
                    </div>
                    <div className="flex gap-1">
                        {colors.slice(0, 6).map(color => (
                            <div
                                key={color.key}
                                className="h-4 w-4 rounded-sm border border-border"
                                style={{ backgroundColor: values[color.key] || '#000000' }}
                                title={color.label}
                            />
                        ))}
                        {colors.length > 6 && <span className="text-xs text-muted-foreground">+{colors.length - 6}</span>}
                    </div>
                </div>
                {description && <CardDescription className="text-xs mt-1 ml-6">{description}</CardDescription>}
            </CardHeader>
            {expanded && (
                <CardContent className="pt-0 pb-3 px-4">
                    <div className="grid gap-1">
                        {colors.map(color => (
                            <InlineColorInput
                                key={color.key}
                                label={color.label}
                                colorKey={color.key}
                                value={values[color.key] || '#000000'}
                                onChange={onChange}
                                disabled={disabled}
                            />
                        ))}
                    </div>
                </CardContent>
            )}
        </Card>
    );
}
