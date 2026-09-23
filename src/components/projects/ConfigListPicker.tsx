import { useMemo, useState } from 'react';
import { Check, ChevronsUpDown, Plus, X } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export interface ConfigListOption {
    /** What is stored in the project config (tool name, agent id, `provider:model`…). */
    value: string;
    /** What the user reads; defaults to the value. */
    label?: string;
    /** Secondary text (source, id when it differs from the label…). */
    hint?: string;
}

interface ConfigListPickerProps {
    value: string[];
    onChange: (next: string[]) => void;
    options: ConfigListOption[];
    placeholder: string;
    /** Prefix on the search box, naming the kind (tools, MCP servers…). */
    searchPlaceholder?: string;
    /** Let the user add a spelling that is not in `options`. Default on. */
    allowCustom?: boolean;
    className?: string;
    disabled?: boolean;
}

/**
 * Multi-value picker for the project run configuration: chips for what is
 * chosen, a chevron that opens a searchable list of everything that exists.
 * The lists (tools, agents, skills, MCP servers, models) used to be free-text
 * comma fields, which asked the user to know the exact spelling of an id.
 * Values not in the catalog are still allowed (typed and added explicitly),
 * because the CLI route always accepted anything.
 */
export function ConfigListPicker({ value, onChange, options, placeholder, searchPlaceholder, allowCustom = true, className, disabled }: ConfigListPickerProps) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState('');

    const labelOf = useMemo(() => {
        const map = new Map(options.map(o => [o.value, o.label ?? o.value]));
        return (v: string) => map.get(v) ?? v;
    }, [options]);
    const selected = useMemo(() => new Set(value), [value]);

    const needle = search.trim().toLowerCase();
    const filtered = useMemo(() => {
        if (!needle) return options;
        return options.filter(
            o => o.value.toLowerCase().includes(needle) || (o.label ?? '').toLowerCase().includes(needle) || (o.hint ?? '').toLowerCase().includes(needle)
        );
    }, [options, needle]);
    const customCandidate =
        allowCustom && search.trim() && !options.some(o => o.value === search.trim()) && !selected.has(search.trim()) ? search.trim() : null;

    const toggle = (v: string) => {
        onChange(selected.has(v) ? value.filter(x => x !== v) : [...value, v]);
        // The list stays open for the next pick; the filter does not, or the
        // next thing typed lands on the tail of the last search.
        setSearch('');
    };
    const remove = (v: string) => onChange(value.filter(x => x !== v));

    return (
        <Popover
            open={open}
            onOpenChange={next => {
                setOpen(next);
                if (!next) setSearch('');
            }}
        >
            <PopoverTrigger asChild>
                <button
                    type="button"
                    role="combobox"
                    aria-expanded={open}
                    disabled={disabled}
                    className={cn(
                        'flex min-h-9 w-full items-center gap-1 rounded-md border bg-background px-2.5 py-1 text-left text-sm transition-colors',
                        'hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50',
                        className
                    )}
                >
                    <span className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                        {value.length === 0 ? (
                            <span className="truncate text-muted-foreground">{placeholder}</span>
                        ) : (
                            value.map(v => (
                                <span key={v} className="inline-flex max-w-full items-center gap-0.5 rounded bg-muted px-1.5 py-0.5 text-foreground">
                                    <span className="truncate">{labelOf(v)}</span>
                                    <span
                                        role="button"
                                        tabIndex={-1}
                                        aria-label={t('common.delete')}
                                        className="-mr-0.5 rounded p-0.5 text-muted-foreground hover:bg-foreground/10 hover:text-foreground"
                                        onPointerDown={e => e.stopPropagation()}
                                        onClick={e => {
                                            e.stopPropagation();
                                            remove(v);
                                        }}
                                    >
                                        <X size={10} />
                                    </span>
                                </span>
                            ))
                        )}
                    </span>
                    {value.length > 1 && !disabled && (
                        // Clears the whole list in one go; with a single chip its own × does the same.
                        <span
                            role="button"
                            tabIndex={-1}
                            title={t('projectCard.picker.clearAll')}
                            aria-label={t('projectCard.picker.clearAll')}
                            className="shrink-0 rounded p-0.5 text-muted-foreground/70 hover:bg-foreground/10 hover:text-foreground"
                            onPointerDown={e => e.stopPropagation()}
                            onClick={e => {
                                e.stopPropagation();
                                onChange([]);
                            }}
                        >
                            <X size={12} />
                        </span>
                    )}
                    <ChevronsUpDown size={12} className="shrink-0 text-muted-foreground" />
                </button>
            </PopoverTrigger>
            <PopoverContent className="w-[--radix-popover-trigger-width] min-w-56 p-0" align="start" onOpenAutoFocus={e => e.preventDefault()}>
                <Command shouldFilter={false}>
                    <CommandInput
                        autoFocus
                        value={search}
                        onValueChange={setSearch}
                        placeholder={searchPlaceholder ?? t('projectCard.picker.search')}
                        className="h-8 text-xs"
                    />
                    <CommandList className="max-h-56">
                        {filtered.length === 0 && !customCandidate && (
                            <CommandEmpty className="py-3 text-xs text-muted-foreground">{t('projectCard.picker.empty')}</CommandEmpty>
                        )}
                        <CommandGroup>
                            {filtered.map(o => {
                                const on = selected.has(o.value);
                                return (
                                    <CommandItem key={o.value} value={o.value} className="text-xs" onSelect={() => toggle(o.value)}>
                                        <Check className={cn('size-3.5', on ? 'opacity-100' : 'opacity-0')} />
                                        <span className="truncate">{o.label ?? o.value}</span>
                                        {o.hint && <span className="ml-auto max-w-32 truncate font-mono text-[10px] text-muted-foreground">{o.hint}</span>}
                                    </CommandItem>
                                );
                            })}
                            {customCandidate && (
                                <CommandItem
                                    value={`__custom__:${customCandidate}`}
                                    className="text-xs"
                                    onSelect={() => {
                                        onChange([...value, customCandidate]);
                                        setSearch('');
                                    }}
                                >
                                    <Plus className="size-3.5" />
                                    <span className="truncate">{t('projectCard.picker.addCustom', { value: customCandidate })}</span>
                                </CommandItem>
                            )}
                        </CommandGroup>
                    </CommandList>
                </Command>
            </PopoverContent>
        </Popover>
    );
}
