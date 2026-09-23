import * as React from 'react';
import { Input } from '@/components/ui/input';

type NumberFieldProps = Omit<React.ComponentProps<typeof Input>, 'type' | 'value' | 'onChange' | 'min' | 'max'> & {
    /** null/undefined shows an empty field (the placeholder). */
    value: number | null | undefined;
    onValueChange: (value: number) => void;
    min?: number;
    max?: number;
    /** Round to whole numbers (default true). */
    integer?: boolean;
};

/**
 * A number input that lets people type. Clamping on every keystroke made
 * fields unusable: typing "1" on the way to "14" snapped to the minimum, one
 * more digit snapped to the maximum, and clearing the field stored NaN. Here
 * the text is a local draft; a value is applied live only once it is complete
 * and in range, and on blur/Enter the draft is clamped (or reverted if empty).
 */
export const NumberField = React.forwardRef<HTMLInputElement, NumberFieldProps>(
    ({ value, onValueChange, min, max, integer = true, onBlur, onKeyDown, onFocus, ...props }, ref) => {
        const shown = value === null || value === undefined ? '' : String(value);
        const [draft, setDraft] = React.useState(shown);
        const focusedRef = React.useRef(false);

        // Outside changes (reset, another window) show up unless the field is being edited.
        React.useEffect(() => {
            if (!focusedRef.current) setDraft(shown);
        }, [shown]);

        const parse = (text: string): number | null => {
            if (text.trim() === '') return null;
            const n = integer ? parseInt(text, 10) : Number(text);
            return Number.isFinite(n) ? n : null;
        };
        const inRange = (n: number) => (min === undefined || n >= min) && (max === undefined || n <= max);
        const clamp = (n: number) => Math.min(max ?? Infinity, Math.max(min ?? -Infinity, n));

        const commit = () => {
            const n = parse(draft);
            if (n === null) {
                setDraft(shown);
                return;
            }
            const next = clamp(n);
            setDraft(String(next));
            if (next !== value) onValueChange(next);
        };

        return (
            <Input
                ref={ref}
                type="number"
                min={min}
                max={max}
                value={draft}
                onChange={e => {
                    setDraft(e.target.value);
                    const n = parse(e.target.value);
                    if (n !== null && inRange(n) && n !== value) onValueChange(n);
                }}
                onFocus={e => {
                    focusedRef.current = true;
                    onFocus?.(e);
                }}
                onBlur={e => {
                    focusedRef.current = false;
                    commit();
                    onBlur?.(e);
                }}
                onKeyDown={e => {
                    if (e.key === 'Enter') commit();
                    onKeyDown?.(e);
                }}
                {...props}
            />
        );
    }
);
NumberField.displayName = 'NumberField';
