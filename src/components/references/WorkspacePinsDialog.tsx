import { useCallback, useEffect, useState } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { PinIcon, XIcon, Loader2Icon } from 'lucide-react';
import { useI18n } from '@/hooks';
import { referencesApiClient } from '@/services/referencesApiClient';
import { workspaceApiClient, type PinnedReference } from '@/services/workspaceApiClient';
import type { ReferenceCandidate } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';

/**
 * Project pinned references (双链 scope) editor. Pins are the objects every
 * thread of this project inherits into <referenced_objects> — set here (or
 * via `alma workspace pin`), never from inside a conversation.
 */
export function WorkspacePinsDialog({
    workspaceId,
    workspaceName,
    open,
    onOpenChange,
}: {
    workspaceId: string | null;
    workspaceName: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const { t } = useI18n();
    const [pins, setPins] = useState<PinnedReference[]>([]);
    const [isLoading, setIsLoading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [query, setQuery] = useState('');
    const [results, setResults] = useState<ReferenceCandidate[]>([]);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (!open || !workspaceId) return;
        setIsLoading(true);
        setError(null);
        setQuery('');
        setResults([]);
        workspaceApiClient
            .getPinnedReferences(workspaceId)
            .then(r => setPins(r.own))
            .catch(err => setError(err instanceof Error ? err.message : String(err)))
            .finally(() => setIsLoading(false));
    }, [open, workspaceId]);

    // Debounced object search across all kinds.
    useEffect(() => {
        if (!open) return;
        const q = query.trim();
        if (!q) {
            setResults([]);
            return;
        }
        const timer = setTimeout(() => {
            referencesApiClient
                .search({ query: q, workspaceId, limit: 12 })
                .then(setResults)
                .catch(() => setResults([]));
        }, 200);
        return () => clearTimeout(timer);
    }, [query, open, workspaceId]);

    const persist = useCallback(
        async (next: PinnedReference[]) => {
            if (!workspaceId) return;
            setPins(next);
            setIsSaving(true);
            setError(null);
            try {
                const r = await workspaceApiClient.setPinnedReferences(workspaceId, next);
                setPins(r.own);
            } catch (err) {
                setError(err instanceof Error ? err.message : String(err));
            } finally {
                setIsSaving(false);
            }
        },
        [workspaceId]
    );

    const addPin = (candidate: ReferenceCandidate) => {
        if (pins.some(p => p.uri === candidate.uri)) return;
        persist([...pins, { uri: candidate.uri, label: candidate.title || candidate.uri }]);
        setQuery('');
        setResults([]);
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[520px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <PinIcon size={16} />
                        {t('workspace.pins.title', { name: workspaceName })}
                    </DialogTitle>
                    <DialogDescription>{t('workspace.pins.description')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-3 px-6 pb-6">
                    {isLoading ? (
                        <div className="flex justify-center py-6">
                            <Loader2Icon className="size-4 animate-spin text-muted-foreground" />
                        </div>
                    ) : (
                        <>
                            {pins.length === 0 ? (
                                <p className="py-2 text-center text-sm text-muted-foreground">{t('workspace.pins.empty')}</p>
                            ) : (
                                <div className="space-y-1">
                                    {pins.map(pin => {
                                        const kind = pin.uri.replace(/^alma:\/\//, '').split('/')[0];
                                        return (
                                            <div key={pin.uri} className="flex items-center gap-2 rounded-md border px-2.5 py-1.5">
                                                <ReferenceKindIcon kind={kind as ReferenceCandidate['kind']} className="shrink-0 text-muted-foreground" />
                                                <span className="flex-1 truncate text-left text-sm">{pin.label}</span>
                                                <span className="max-w-44 truncate font-mono text-[11px] text-muted-foreground">{pin.uri}</span>
                                                <Button
                                                    size="icon-xs"
                                                    variant="ghost"
                                                    className="text-muted-foreground hover:text-destructive"
                                                    onClick={() => persist(pins.filter(p => p.uri !== pin.uri))}
                                                    aria-label={t('common.delete')}
                                                >
                                                    <XIcon size={13} />
                                                </Button>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                            <Input
                                value={query}
                                onChange={e => setQuery(e.target.value)}
                                placeholder={t('workspace.pins.searchPlaceholder')}
                                spellCheck={false}
                                className="h-9"
                            />
                            {results.length > 0 && (
                                <div className="max-h-56 space-y-0.5 overflow-y-auto rounded-md border p-1">
                                    {results
                                        .filter(r => !pins.some(p => p.uri === r.uri))
                                        .map(candidate => (
                                            <button
                                                key={candidate.uri}
                                                type="button"
                                                className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left transition-colors hover:bg-muted"
                                                onClick={() => addPin(candidate)}
                                            >
                                                <ReferenceKindIcon kind={candidate.kind} className="shrink-0 text-muted-foreground" />
                                                <span className="flex-1 truncate text-left text-sm">{candidate.title}</span>
                                                {candidate.subtitle && (
                                                    <span className="max-w-40 truncate text-xs text-muted-foreground">{candidate.subtitle}</span>
                                                )}
                                            </button>
                                        ))}
                                </div>
                            )}
                            {isSaving && <p className="text-xs text-muted-foreground">{t('workspace.pins.saving')}</p>}
                            {error && <p className="text-xs text-destructive">{error}</p>}
                        </>
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
