import { useEffect, useMemo, useState } from 'react';
import { Blocks, ChevronDown, Loader2, Search } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ProviderBrandIcon } from '@/components/ui/provider-brand-icon';
import { getCachedProviderIconData, loadProviderIconData } from '@/components/ui/provider-icon-loader';
import type { ProviderIconMeta } from '@/components/ui/provider-icon-data';
import { cn } from '@/lib/utils';

interface ProviderIconPickerProps {
    value?: string | null;
    onChange: (iconId: string | null) => void;
    className?: string;
}

export function ProviderIconPicker({ value, onChange, className }: ProviderIconPickerProps) {
    const [open, setOpen] = useState(false);
    const [list, setList] = useState<ProviderIconMeta[] | null>(() => getCachedProviderIconData()?.list ?? null);
    const [search, setSearch] = useState('');

    // Load the icon catalog the first time the picker is opened.
    useEffect(() => {
        if (!open || list) return;
        let active = true;
        loadProviderIconData().then(d => {
            if (active) setList(d.list);
        });
        return () => {
            active = false;
        };
    }, [open, list]);

    const filtered = useMemo(() => {
        if (!list) return [];
        const q = search.trim().toLowerCase();
        if (!q) return list;
        return list.filter(i => i.title.toLowerCase().includes(q) || i.id.toLowerCase().includes(q));
    }, [list, search]);

    const selectedTitle = useMemo(() => list?.find(i => i.id === value)?.title ?? value, [list, value]);

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button type="button" variant="outline" className={cn('h-10 w-full justify-start gap-2 font-normal', className)}>
                    {value ? (
                        <ProviderBrandIcon
                            iconId={value}
                            className="size-5 shrink-0 text-foreground/70"
                            fallback={<Blocks className="size-5 shrink-0 text-foreground/40" />}
                        />
                    ) : (
                        <Blocks className="size-5 shrink-0 text-foreground/40" />
                    )}
                    <span className="flex-1 truncate text-left">{value ? selectedTitle : 'Default icon'}</span>
                    <ChevronDown className="size-4 shrink-0 opacity-50" />
                </Button>
            </PopoverTrigger>
            <PopoverContent className="w-[var(--radix-popover-trigger-width)] min-w-[300px] p-0" align="start">
                <div className="flex items-center gap-2 border-b px-3">
                    <Search className="size-4 shrink-0 opacity-50" />
                    <input
                        autoFocus
                        value={search}
                        onChange={e => setSearch(e.target.value)}
                        placeholder="Search icons…"
                        className="h-10 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
                    />
                </div>
                <div className="max-h-[280px] overflow-y-auto p-2">
                    {!list ? (
                        <div className="flex items-center justify-center gap-2 py-10 text-sm text-muted-foreground">
                            <Loader2 className="size-4 animate-spin" />
                            Loading icons…
                        </div>
                    ) : (
                        <div className="grid grid-cols-7 gap-1">
                            {/* Reset to default */}
                            <button
                                type="button"
                                title="Default icon"
                                onClick={() => {
                                    onChange(null);
                                    setOpen(false);
                                }}
                                className={cn(
                                    'flex aspect-square items-center justify-center rounded-md border border-transparent transition-colors hover:bg-muted',
                                    !value && 'border-primary bg-primary/10'
                                )}
                            >
                                <Blocks className="size-5 text-foreground/40" />
                            </button>
                            {filtered.map(item => (
                                <button
                                    key={item.id}
                                    type="button"
                                    title={item.title}
                                    onClick={() => {
                                        onChange(item.id);
                                        setOpen(false);
                                    }}
                                    className={cn(
                                        'flex aspect-square items-center justify-center rounded-md border border-transparent transition-colors hover:bg-muted',
                                        value === item.id && 'border-primary bg-primary/10'
                                    )}
                                >
                                    <ProviderBrandIcon iconId={item.id} className="size-5 text-foreground/70" />
                                </button>
                            ))}
                            {filtered.length === 0 && <div className="col-span-7 py-10 text-center text-sm text-muted-foreground">No icons found</div>}
                        </div>
                    )}
                </div>
            </PopoverContent>
        </Popover>
    );
}
