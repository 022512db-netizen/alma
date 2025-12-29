import { HexColorPicker, HexColorInput } from 'react-colorful';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { cn } from '@/lib/utils';
import { useCallback, useState } from 'react';

interface ColorPickerProps {
    value: string;
    onChange: (value: string) => void;
    className?: string;
    disabled?: boolean;
}

export function ColorPicker({ value, onChange, className, disabled }: ColorPickerProps) {
    const [open, setOpen] = useState(false);

    const handleChange = useCallback(
        (newColor: string) => {
            onChange(newColor);
        },
        [onChange]
    );

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild disabled={disabled}>
                <button
                    type="button"
                    className={cn(
                        'flex h-8 w-full items-center gap-2 rounded-md border border-input bg-background px-2 text-sm ring-offset-background',
                        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2',
                        'disabled:cursor-not-allowed disabled:opacity-50',
                        className
                    )}
                    disabled={disabled}
                >
                    <div className="h-5 w-5 shrink-0 rounded border border-border" style={{ backgroundColor: value }} />
                    <span className="flex-1 truncate text-left font-mono text-xs">{value}</span>
                </button>
            </PopoverTrigger>
            <PopoverContent className="w-auto p-3" align="start">
                <div className="flex flex-col gap-3">
                    <HexColorPicker color={value} onChange={handleChange} />
                    <div className="flex items-center gap-2">
                        <div className="h-8 w-8 shrink-0 rounded border border-border" style={{ backgroundColor: value }} />
                        <HexColorInput
                            color={value}
                            onChange={handleChange}
                            prefixed
                            className={cn(
                                'flex h-8 w-full rounded-md border border-input bg-background px-3 py-1 text-sm font-mono',
                                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2'
                            )}
                        />
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}

interface ColorInputProps {
    label: string;
    value: string;
    onChange: (value: string) => void;
    description?: string;
    disabled?: boolean;
}

export function ColorInput({ label, value, onChange, description, disabled }: ColorInputProps) {
    return (
        <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between gap-2">
                <label className="text-sm font-medium text-foreground">{label}</label>
            </div>
            <ColorPicker value={value} onChange={onChange} disabled={disabled} />
            {description && <p className="text-xs text-muted-foreground">{description}</p>}
        </div>
    );
}

// Inline color input with label on left
interface InlineColorInputProps {
    label: string;
    colorKey: string;
    value: string;
    onChange: (key: string, value: string) => void;
    disabled?: boolean;
}

export function InlineColorInput({ label, colorKey, value, onChange, disabled }: InlineColorInputProps) {
    return (
        <div className="flex items-center justify-between gap-3 py-1">
            <span className="text-sm text-foreground font-mono">{label}</span>
            <div className="w-32">
                <ColorPicker value={value} onChange={newVal => onChange(colorKey, newVal)} disabled={disabled} />
            </div>
        </div>
    );
}
