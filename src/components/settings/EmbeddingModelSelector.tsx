import { useState, useMemo, useRef, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { ChevronDown, Check, Search } from 'lucide-react';
import { cn } from '@/lib/utils';

interface EmbeddingModelSelectorProps {
    value?: string;
    onChange: (value: string | undefined) => void;
    placeholder?: string;
}

interface EmbeddingModelOption {
    id: string;
    name: string;
    provider: string;
    dimensions: number;
}

// Common embedding models with their dimensions
const EMBEDDING_MODELS: EmbeddingModelOption[] = [
    // OpenAI models
    { id: 'text-embedding-3-small', name: 'text-embedding-3-small', provider: 'OpenAI', dimensions: 1536 },
    { id: 'text-embedding-3-large', name: 'text-embedding-3-large', provider: 'OpenAI', dimensions: 3072 },
    { id: 'text-embedding-ada-002', name: 'text-embedding-ada-002', provider: 'OpenAI', dimensions: 1536 },
];

const DEFAULT_MODEL = 'text-embedding-3-small';

export function EmbeddingModelSelector({ value, onChange, placeholder }: EmbeddingModelSelectorProps) {
    const { t } = useI18n();
    const [isOpen, setIsOpen] = useState(false);
    const [search, setSearch] = useState('');
    const containerRef = useRef<HTMLDivElement>(null);

    const effectiveValue = value || DEFAULT_MODEL;

    // Filter models by search
    const filteredModels = useMemo(() => {
        if (!search.trim()) return EMBEDDING_MODELS;
        const searchLower = search.toLowerCase();
        return EMBEDDING_MODELS.filter(m => m.id.toLowerCase().includes(searchLower) || m.provider.toLowerCase().includes(searchLower));
    }, [search]);

    // Group models by provider
    const groupedModels = useMemo(() => {
        const groups: Record<string, EmbeddingModelOption[]> = {};
        for (const model of filteredModels) {
            if (!groups[model.provider]) {
                groups[model.provider] = [];
            }
            groups[model.provider].push(model);
        }
        return groups;
    }, [filteredModels]);

    // Get display text for current value
    const displayText = useMemo(() => {
        if (!effectiveValue) return null;
        const model = EMBEDDING_MODELS.find(m => m.id === effectiveValue);
        if (model) return model.name;
        return effectiveValue;
    }, [effectiveValue]);

    // Close dropdown when clicking outside
    useEffect(() => {
        const handleClickOutside = (event: MouseEvent) => {
            if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
                setIsOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, []);

    return (
        <div className="space-y-2">
            <div ref={containerRef} className="relative">
                <Button
                    variant="outline"
                    role="combobox"
                    aria-expanded={isOpen}
                    className="w-full justify-between font-normal"
                    onClick={() => setIsOpen(!isOpen)}
                >
                    <span className="flex items-center gap-2 truncate">
                        {displayText ? (
                            <>
                                <span className="truncate font-mono text-sm">{displayText}</span>
                                {!value && <span className="text-xs text-muted-foreground shrink-0">({t('settings.memory.defaultModel')})</span>}
                            </>
                        ) : (
                            <span className="text-muted-foreground">{placeholder || t('settings.memory.selectEmbeddingModel')}</span>
                        )}
                    </span>
                    <ChevronDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                </Button>

                {isOpen && (
                    <div className="absolute z-50 mt-1 w-full rounded-md border bg-popover shadow-lg">
                        <div className="p-3 border-b">
                            <div className="relative">
                                <Search className="absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                                <Input
                                    placeholder={t('settings.memory.searchEmbeddingModels')}
                                    value={search}
                                    onChange={e => setSearch(e.target.value)}
                                    className="pl-7 h-6 py-0.5 text-sm"
                                    autoFocus
                                />
                            </div>
                        </div>
                        <div className="max-h-[300px] overflow-y-auto">
                            <div className="p-1">
                                {/* Clear selection option */}
                                {value && (
                                    <button
                                        className={cn(
                                            'relative flex w-full cursor-pointer select-none items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none transition-colors',
                                            'hover:bg-primary/15 dark:hover:bg-primary/25 text-muted-foreground'
                                        )}
                                        onClick={() => {
                                            onChange(undefined);
                                            setIsOpen(false);
                                            setSearch('');
                                        }}
                                    >
                                        <span className="text-sm">{t('settings.memory.useDefaultEmbeddingModel')}</span>
                                    </button>
                                )}

                                {Object.keys(groupedModels).length === 0 ? (
                                    <div className="py-6 text-center text-sm text-muted-foreground">{t('settings.memory.noEmbeddingModelsFound')}</div>
                                ) : (
                                    Object.entries(groupedModels).map(([provider, models]) => (
                                        <div key={provider}>
                                            <div className="px-2 py-1.5 text-xs font-semibold text-muted-foreground">{provider}</div>
                                            {models.map(model => {
                                                const isSelected = effectiveValue === model.id;
                                                const isDefault = model.id === DEFAULT_MODEL;
                                                return (
                                                    <button
                                                        key={model.id}
                                                        className={cn(
                                                            'relative flex w-full cursor-pointer select-none items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none transition-colors',
                                                            'hover:bg-primary/15 dark:hover:bg-primary/25',
                                                            isSelected && 'bg-primary/20 dark:bg-primary/30'
                                                        )}
                                                        onClick={() => {
                                                            onChange(model.id);
                                                            setIsOpen(false);
                                                            setSearch('');
                                                        }}
                                                    >
                                                        <span className="absolute right-2 flex size-3.5 items-center justify-center">
                                                            <Check className={cn('h-4 w-4', isSelected ? 'opacity-100' : 'opacity-0')} />
                                                        </span>
                                                        <div className="flex flex-col items-start">
                                                            <span className="font-mono text-sm">{model.name}</span>
                                                            <span className="text-xs text-muted-foreground">
                                                                {model.dimensions} {t('settings.memory.dimensions')}
                                                                {isDefault && ` • ${t('settings.memory.defaultModel')}`}
                                                            </span>
                                                        </div>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    ))
                                )}
                            </div>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}
