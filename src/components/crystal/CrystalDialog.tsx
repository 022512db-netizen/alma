import { useState } from 'react';
import useSWR from 'swr';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Gem, Loader2, Wand2, AlertTriangle, Check } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { crystalApiClient, type CrystalDetail } from '@/services/crystalApiClient';

/**
 * Crystal detail: origin trail, materials, the fixed per-type checklist, LLM
 * prefill (draft only, provenance required), and the crystallization preview
 * whose confirm button is the ONLY path to a formal @-object. The server
 * re-validates on confirm regardless of what this UI shows.
 */
export function CrystalDialog({
    crystalId,
    onOpenChange,
    onOpenRelated,
}: {
    crystalId: string | null;
    onOpenChange: (open: boolean) => void;
    /** Jump to a related crystal without closing the dock. */
    onOpenRelated?: (id: string) => void;
}) {
    const { t } = useI18n();
    const [isPrefilling, setIsPrefilling] = useState(false);
    const [isConfirming, setIsConfirming] = useState(false);
    const [nameDraft, setNameDraft] = useState<string | null>(null);
    const { data, mutate } = useSWR(crystalId ? ['crystal-detail', crystalId] : null, () => crystalApiClient.getCrystal(crystalId!), {
        revalidateOnFocus: false,
    });

    const close = () => onOpenChange(false);
    const detail: CrystalDetail | undefined = data;
    const isFormal = detail?.stage === 'formal';
    const ready = !!detail?.validation?.ready;

    const originLabel = detail ? (detail.origin === 'seed' ? t('crystal.originSeed') : t('crystal.originNucleus')) : '';

    return (
        <Dialog open={crystalId !== null} onOpenChange={open => !open && close()}>
            <DialogContent className="sm:max-w-[560px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <Gem size={15} className={cn(isFormal ? 'text-primary' : 'text-muted-foreground')} />
                        {detail?.name ?? '…'}
                        <span className="rounded-full border border-border/60 px-2 py-0.5 text-[11px] font-normal text-muted-foreground">
                            {isFormal ? t('crystal.stageFormal') : `${originLabel} · ${t('crystal.stageCandidate')}`}
                        </span>
                    </DialogTitle>
                    <DialogDescription>
                        {detail?.termStats
                            ? t('crystal.termStats', {
                                  count: detail.termStats.count,
                                  turns: detail.termStats.turns,
                                  threads: detail.termStats.threads,
                                  days: detail.termStats.days,
                              })
                            : t('crystal.subtitle')}
                    </DialogDescription>
                </DialogHeader>

                <div className="max-h-[60vh] space-y-4 overflow-y-auto px-6 pb-2">
                    {/* Materials — the traceable origin, every entry a pointer. */}
                    {detail && (
                        <div>
                            <p className="mb-1 text-xs font-medium text-muted-foreground">{t('crystal.materials', { count: detail.materials.length })}</p>
                            <div className="max-h-28 space-y-0.5 overflow-y-auto rounded-md border border-border/60 p-1.5">
                                {detail.materials.length === 0 && <p className="px-1 text-[11px] text-muted-foreground/70">{t('crystal.noMaterials')}</p>}
                                {detail.materials.map(m => (
                                    <p key={m.id} className="truncate px-1 font-mono text-[11px] text-muted-foreground">
                                        [{m.kind}
                                        {m.source === 'auto' ? '·auto' : ''}] {String(m.ref.anchorId ?? m.ref.bundleId ?? m.ref.text ?? '')}
                                    </p>
                                ))}
                            </div>
                        </div>
                    )}

                    {/* Related crystals — a COMPUTED overlap of formation
                        materials, never an AI claim about meaning. Every
                        relation is checkable by opening the shared turns. */}
                    {detail && detail.related?.length > 0 && (
                        <div>
                            <p className="mb-1 text-xs font-medium text-muted-foreground">{t('crystal.related')}</p>
                            <div className="flex flex-wrap gap-1">
                                {detail.related.map(rel => (
                                    <button
                                        key={rel.id}
                                        type="button"
                                        onClick={() => onOpenRelated?.(rel.id)}
                                        className="flex items-center gap-1 rounded-full border border-border/60 px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    >
                                        <Gem size={10} className={cn(rel.stage === 'formal' ? 'text-primary' : '')} />
                                        {rel.name}
                                        <span className="text-[10px] text-muted-foreground/70">{t('crystal.sharedMaterials', { count: rel.shared })}</span>
                                    </button>
                                ))}
                            </div>
                        </div>
                    )}

                    {/* Type selection initializes the fixed checklist. */}
                    {detail && !isFormal && (
                        <div>
                            <p className="mb-1 text-xs font-medium text-muted-foreground">{t('crystal.type')}</p>
                            <div className="flex flex-wrap gap-1">
                                {['entity', 'concept', 'claim', 'process', 'rule', 'project'].map(type => (
                                    <button
                                        key={type}
                                        type="button"
                                        onClick={async () => {
                                            await crystalApiClient.setType(detail.id, type);
                                            mutate();
                                        }}
                                        className={cn(
                                            'rounded-full border px-2.5 py-0.5 text-xs transition-colors',
                                            detail.type === type
                                                ? 'border-primary/50 bg-primary/10 text-primary'
                                                : 'border-border/60 text-muted-foreground hover:bg-muted'
                                        )}
                                    >
                                        {t(`crystal.type_${type}`)}
                                    </button>
                                ))}
                            </div>
                        </div>
                    )}

                    {/* Fixed checklist for the chosen type. */}
                    {detail?.checklistSpec && (
                        <div>
                            <div className="mb-1 flex items-center justify-between">
                                <p className="text-xs font-medium text-muted-foreground">{t('crystal.checklist')}</p>
                                {!isFormal && (
                                    <Button
                                        size="sm"
                                        variant="ghost"
                                        className="h-6 gap-1 px-2 text-xs text-muted-foreground"
                                        disabled={isPrefilling || detail.materials.length === 0}
                                        onClick={async () => {
                                            setIsPrefilling(true);
                                            try {
                                                await crystalApiClient.prefill(detail.id);
                                                mutate();
                                            } catch {
                                                /* no model / no materials — leave fields manual */
                                            } finally {
                                                setIsPrefilling(false);
                                            }
                                        }}
                                    >
                                        {isPrefilling ? <Loader2 size={11} className="animate-spin" /> : <Wand2 size={11} />}
                                        {t('crystal.prefill')}
                                    </Button>
                                )}
                            </div>
                            <div className="space-y-2">
                                {detail.checklistSpec.map(field => {
                                    const entry = detail.checklist[field];
                                    const missing = detail.validation?.missing.includes(field);
                                    const conflicted = detail.validation?.conflicted.includes(field);
                                    return (
                                        <div key={field} className="rounded-md border border-border/60 p-2">
                                            <div className="mb-1 flex items-center gap-1.5">
                                                <span className="text-[11px] font-medium text-foreground">{t(`crystal.field_${field}`)}</span>
                                                {missing && <span className="text-[10px] text-muted-foreground/70">{t('crystal.fieldMissing')}</span>}
                                                {conflicted && (
                                                    <span className="flex items-center gap-0.5 text-[10px] text-amber-600">
                                                        <AlertTriangle size={10} />
                                                        {t('crystal.fieldConflict')}
                                                    </span>
                                                )}
                                                {!isFormal && entry && (
                                                    <button
                                                        type="button"
                                                        className="ml-auto text-[10px] text-muted-foreground/70 hover:text-foreground"
                                                        onClick={async () => {
                                                            await crystalApiClient.editChecklist(detail.id, field, { conflict: !entry.conflict });
                                                            mutate();
                                                        }}
                                                    >
                                                        {entry.conflict ? t('crystal.clearConflict') : t('crystal.markConflict')}
                                                    </button>
                                                )}
                                            </div>
                                            {isFormal ? (
                                                <p className="whitespace-pre-wrap text-xs text-foreground">{entry?.value ?? ''}</p>
                                            ) : (
                                                <Textarea
                                                    defaultValue={entry?.value ?? ''}
                                                    placeholder={t('crystal.fieldPlaceholder')}
                                                    className="min-h-[34px] resize-none border-0 bg-muted/40 p-1.5 text-xs shadow-none"
                                                    onBlur={async e => {
                                                        const value = e.target.value;
                                                        if (value === (entry?.value ?? '')) return;
                                                        await crystalApiClient.editChecklist(detail.id, field, {
                                                            value,
                                                            sources: entry?.sources?.length ? entry.sources : ['user:manual'],
                                                        });
                                                        mutate();
                                                    }}
                                                />
                                            )}
                                            {entry?.sources && entry.sources.length > 0 && (
                                                <p className="mt-1 truncate font-mono text-[10px] text-muted-foreground/70">
                                                    {t('crystal.sources')}: {entry.sources.join(', ')}
                                                </p>
                                            )}
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    )}

                    {/* Crystallization preview — name is editable right here. */}
                    {detail && !isFormal && ready && (
                        <div className="rounded-md border border-primary/40 bg-primary/5 p-2.5">
                            <p className="mb-1.5 flex items-center gap-1 text-xs font-medium text-primary">
                                <Check size={12} />
                                {t('crystal.readyTitle')}
                            </p>
                            <p className="mb-2 text-[11px] text-muted-foreground">{t('crystal.readyHint')}</p>
                            <Input value={nameDraft ?? detail.name} onChange={e => setNameDraft(e.target.value)} className="h-7 bg-background text-xs" />
                        </div>
                    )}
                </div>

                <DialogFooter>
                    {detail && !isFormal && (
                        <>
                            <Button
                                size="sm"
                                variant="ghost"
                                onClick={async () => {
                                    await crystalApiClient.cancel(detail.id);
                                    close();
                                }}
                            >
                                {t('crystal.cancelToBackpack')}
                            </Button>
                            <Button
                                size="sm"
                                disabled={!ready || isConfirming}
                                onClick={async () => {
                                    setIsConfirming(true);
                                    try {
                                        await crystalApiClient.confirm(detail.id, { name: nameDraft ?? undefined });
                                        mutate();
                                    } finally {
                                        setIsConfirming(false);
                                    }
                                }}
                            >
                                {isConfirming ? <Loader2 size={12} className="animate-spin" /> : t('crystal.confirm')}
                            </Button>
                        </>
                    )}
                    {isFormal && (
                        <Button size="sm" variant="ghost" onClick={close}>
                            {t('common.close')}
                        </Button>
                    )}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
