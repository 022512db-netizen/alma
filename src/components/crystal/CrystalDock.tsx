import { useEffect, useRef, useState } from 'react';
import useSWR from 'swr';
import { Gem, Moon, ArrowUpFromDot } from 'lucide-react';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types/chat';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { crystalApiClient, type CrystalSummary } from '@/services/crystalApiClient';
import { CrystalDialog } from './CrystalDialog';

/**
 * 结晶区 — quiet sidebar dock. A Gem button opens the dock: the 3 hard seed
 * slots, the anonymous contour hint ("待产生晶核: N", deliberately unnamed and
 * unclickable), the dormant backpack, and formal crystals. Everything deeper
 * (materials, checklist, crystallization preview) lives in CrystalDialog.
 */
export function CrystalDock({ className }: { className?: string }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const [activeCrystalId, setActiveCrystalId] = useState<string | null>(null);
    // A quiet unread dot on the dock button: something condensed while the
    // popover was closed. Cleared by opening it — the dock never nags.
    const [hasNews, setHasNews] = useState(false);
    const openRef = useRef(open);
    openRef.current = open;
    const { data, mutate } = useSWR(open ? ['crystal-overview'] : null, () => crystalApiClient.getOverview(), {
        revalidateOnFocus: false,
        dedupingInterval: 3000,
    });

    // Live: 结晶 broadcasts. Open dock → refetch; closed dock → just the dot.
    useEffect(() => {
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (typeof message.type !== 'string' || !message.type.startsWith('crystal_')) return;
            if (openRef.current) mutate();
            // A contour change is deliberately NOT news: at that stage the user
            // is not supposed to be nudged toward anything (no name, no click).
            else if (message.type !== 'crystal_contour_changed') setHasNews(true);
        });
    }, [mutate]);

    useEffect(() => {
        if (open) setHasNews(false);
    }, [open]);

    const slots: Array<CrystalSummary | null> = [];
    const capacity = data?.slotCapacity ?? 3;
    for (let i = 1; i <= capacity; i++) {
        slots.push(data?.slots.find(s => s.slot === i) ?? null);
    }
    const hasAnything = (data?.slots.length ?? 0) + (data?.backpack.length ?? 0) + (data?.formal.length ?? 0) + (data?.contourCount ?? 0) > 0;

    const row = (crystal: CrystalSummary, actions: React.ReactNode) => (
        <div key={crystal.id} className="group flex items-center gap-1.5 rounded-md px-1.5 py-1 hover:bg-muted">
            <Gem size={12} className={cn('shrink-0', crystal.stage === 'formal' ? 'text-primary' : 'text-muted-foreground')} />
            <button type="button" className="min-w-0 flex-1 truncate text-left text-xs text-foreground" onClick={() => setActiveCrystalId(crystal.id)}>
                {crystal.name}
            </button>
            {crystal.notified === 1 && crystal.stage === 'candidate' && <span className="size-1.5 shrink-0 rounded-full bg-primary" />}
            <div className="flex shrink-0 items-center opacity-0 transition-opacity group-hover:opacity-100">{actions}</div>
        </div>
    );

    return (
        <>
            <Popover open={open} onOpenChange={setOpen}>
                <PopoverTrigger asChild>
                    <Button size="icon-xs" variant="ghost" className={cn('relative shrink-0 text-muted-foreground', className)} title={t('crystal.dockTitle')}>
                        <Gem size={13} />
                        {hasNews && <span className="absolute right-0.5 top-0.5 size-1.5 rounded-full bg-primary" />}
                    </Button>
                </PopoverTrigger>
                <PopoverContent side="top" align="start" className="w-64 p-2">
                    <p className="px-1.5 pb-1.5 text-[11px] font-medium text-muted-foreground">{t('crystal.dockTitle')}</p>

                    {/* 3 hard slots */}
                    <div className="space-y-0.5">
                        {slots.map((seed, i) =>
                            seed ? (
                                row(
                                    seed,
                                    <Button
                                        size="icon-xs"
                                        variant="ghost"
                                        className="text-muted-foreground"
                                        title={t('crystal.recall')}
                                        onClick={async () => {
                                            await crystalApiClient.setSlot(seed.id, null);
                                            mutate();
                                        }}
                                    >
                                        <Moon size={11} />
                                    </Button>
                                )
                            ) : (
                                <div key={`empty-${i}`} className="flex items-center gap-1.5 rounded-md border border-dashed border-border/60 px-1.5 py-1">
                                    <span className="text-[11px] text-muted-foreground/60">{t('crystal.emptySlot', { n: i + 1 })}</span>
                                </div>
                            )
                        )}
                    </div>

                    {/* Anonymous contour hint — no names, not clickable (解谜禁止). */}
                    {(data?.contourCount ?? 0) > 0 && (
                        <p className="mt-2 px-1.5 text-[11px] text-muted-foreground/70">{t('crystal.contourHint', { count: data!.contourCount })}</p>
                    )}

                    {/* Backpack */}
                    {(data?.backpack.length ?? 0) > 0 && (
                        <div className="mt-2 border-t border-border/60 pt-1.5">
                            <p className="px-1.5 pb-1 text-[11px] text-muted-foreground">{t('crystal.backpack')}</p>
                            <div className="max-h-40 space-y-0.5 overflow-y-auto">
                                {data!.backpack.map(c =>
                                    row(
                                        c,
                                        c.origin === 'seed' ? (
                                            <Button
                                                size="icon-xs"
                                                variant="ghost"
                                                className="text-muted-foreground"
                                                title={t('crystal.wake')}
                                                onClick={async () => {
                                                    try {
                                                        const used = new Set((data?.slots ?? []).map(s => s.slot));
                                                        let slot = 1;
                                                        while (used.has(slot)) slot += 1;
                                                        await crystalApiClient.setSlot(c.id, slot);
                                                        mutate();
                                                    } catch {
                                                        /* slots full — dialog explains */
                                                    }
                                                }}
                                            >
                                                <ArrowUpFromDot size={11} />
                                            </Button>
                                        ) : null
                                    )
                                )}
                            </div>
                        </div>
                    )}

                    {/* Formal crystals */}
                    {(data?.formal.length ?? 0) > 0 && (
                        <div className="mt-2 border-t border-border/60 pt-1.5">
                            <p className="px-1.5 pb-1 text-[11px] text-muted-foreground">{t('crystal.formal')}</p>
                            <div className="max-h-32 space-y-0.5 overflow-y-auto">{data!.formal.map(c => row(c, null))}</div>
                        </div>
                    )}

                    {!hasAnything && <p className="px-1.5 py-2 text-[11px] text-muted-foreground/70">{t('crystal.empty')}</p>}
                </PopoverContent>
            </Popover>

            <CrystalDialog
                crystalId={activeCrystalId}
                onOpenChange={openState => {
                    if (!openState) setActiveCrystalId(null);
                    mutate();
                }}
                onOpenRelated={setActiveCrystalId}
            />
        </>
    );
}
