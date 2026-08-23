import { useEffect, useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Gem, RotateCcw } from 'lucide-react';
import { useI18n } from '@/hooks';
import { crystalApiClient, type CrystalConfig } from '@/services/crystalApiClient';

/**
 * 结晶 budget dials. The passive path spends one small-model call per user
 * turn, so it is switchable here, and the condensation gates are the user's
 * to set — this is the "明确预算" half of the design, not a tuning toy.
 */
export function CrystalCard() {
    const { t } = useI18n();
    const { data, mutate } = useSWR(['crystal-config'], () => crystalApiClient.getConfig(), { revalidateOnFocus: false });
    const [draft, setDraft] = useState<CrystalConfig | null>(null);
    const [isSaving, setIsSaving] = useState(false);

    useEffect(() => {
        if (data?.config) setDraft(data.config);
    }, [data?.config]);

    const save = async (next: CrystalConfig) => {
        setDraft(next);
        setIsSaving(true);
        try {
            await crystalApiClient.setConfig(next);
            mutate();
        } finally {
            setIsSaving(false);
        }
    };

    if (!draft) return null;

    const gateRow = (which: 'contour' | 'nucleus') => (
        <div className="flex items-center gap-2">
            <span className="w-16 shrink-0 text-xs text-muted-foreground">{t(`crystal.settings.${which}`)}</span>
            {(['count', 'turns', 'spread'] as const).map(field => (
                <label key={field} className="flex items-center gap-1">
                    <span className="text-[11px] text-muted-foreground/70">{t(`crystal.settings.${field}`)}</span>
                    <Input
                        type="number"
                        min={1}
                        value={draft[which][field]}
                        onChange={e => setDraft({ ...draft, [which]: { ...draft[which], [field]: Number(e.target.value) } })}
                        onBlur={() => save(draft)}
                        className="h-7 w-14 px-1.5 text-center text-xs"
                    />
                </label>
            ))}
        </div>
    );

    return (
        <Card className="p-4">
            <div className="mb-1 flex items-center gap-2">
                <Gem size={14} className="text-muted-foreground" />
                <h3 className="text-sm font-medium">{t('crystal.settings.title')}</h3>
                {isSaving && <span className="text-[11px] text-muted-foreground">{t('common.saving')}</span>}
                <Button
                    size="sm"
                    variant="ghost"
                    className="ml-auto h-6 gap-1 px-2 text-xs text-muted-foreground"
                    onClick={() => data?.defaults && save(data.defaults)}
                >
                    <RotateCcw size={11} />
                    {t('crystal.settings.reset')}
                </Button>
            </div>
            <p className="mb-3 text-xs text-muted-foreground">{t('crystal.settings.description')}</p>

            <div className="space-y-3">
                <label className="flex items-start gap-2">
                    <Switch checked={draft.passiveEnabled} onCheckedChange={v => save({ ...draft, passiveEnabled: v })} />
                    <span className="text-xs">
                        <span className="text-foreground">{t('crystal.settings.passive')}</span>
                        <span className="block text-muted-foreground">{t('crystal.settings.passiveHint')}</span>
                    </span>
                </label>

                <label className="flex items-start gap-2">
                    <Switch checked={draft.semanticScanEnabled} onCheckedChange={v => save({ ...draft, semanticScanEnabled: v })} />
                    <span className="text-xs">
                        <span className="text-foreground">{t('crystal.settings.semantic')}</span>
                        <span className="block text-muted-foreground">{t('crystal.settings.semanticHint')}</span>
                    </span>
                </label>

                <div className="space-y-2 border-t border-border/60 pt-3">
                    <p className="text-xs text-muted-foreground">{t('crystal.settings.gatesHint')}</p>
                    {gateRow('contour')}
                    {gateRow('nucleus')}
                    <div className="flex items-center gap-2">
                        <span className="w-16 shrink-0 text-xs text-muted-foreground">{t('crystal.settings.dormant')}</span>
                        <Input
                            type="number"
                            min={1}
                            value={draft.dormantDays}
                            onChange={e => setDraft({ ...draft, dormantDays: Number(e.target.value) })}
                            onBlur={() => save(draft)}
                            className="h-7 w-16 px-1.5 text-center text-xs"
                        />
                        <span className="text-[11px] text-muted-foreground/70">{t('crystal.settings.days')}</span>
                    </div>
                </div>
            </div>
        </Card>
    );
}
