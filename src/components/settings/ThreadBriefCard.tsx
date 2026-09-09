import { useEffect, useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Compass, RotateCcw } from 'lucide-react';
import { useI18n } from '@/hooks';
import { threadBriefApiClient, type ThreadBriefConfig } from '@/services/threadBriefApiClient';

/**
 * 线索摘要 budget dials.
 *
 * This pipeline spends a small-model call whenever a conversation grows
 * substantively, so the switch and the gates belong to the user (postmortem
 * 202: background automation without user-facing dials is an incident
 * waiting to happen). The cluster gates are the honest ones — they decide how
 * much recurrence Alma insists on before it dares call something a project.
 */
export function ThreadBriefCard() {
    const { t } = useI18n();
    const { data, mutate } = useSWR(['thread-brief-config'], () => threadBriefApiClient.getConfig(), { revalidateOnFocus: false });
    const [draft, setDraft] = useState<ThreadBriefConfig | null>(null);
    const [isSaving, setIsSaving] = useState(false);

    useEffect(() => {
        if (data?.config) setDraft(data.config);
    }, [data?.config]);

    const save = async (next: ThreadBriefConfig) => {
        setDraft(next);
        setIsSaving(true);
        try {
            await threadBriefApiClient.setConfig(next);
            mutate();
        } finally {
            setIsSaving(false);
        }
    };

    if (!draft) return null;

    const numberField = (label: string, value: number, onChange: (n: number) => void, min = 0) => (
        <label className="flex items-center gap-1">
            <span className="text-[11px] text-muted-foreground/70">{label}</span>
            <Input
                type="number"
                min={min}
                value={value}
                onChange={e => onChange(Number(e.target.value))}
                onBlur={() => save(draft)}
                className="h-7 w-16 px-1.5 text-center text-xs"
            />
        </label>
    );

    return (
        <Card className="p-4">
            <div className="mb-1 flex items-center gap-2">
                <Compass size={14} className="text-muted-foreground" />
                <h3 className="text-sm font-medium">{t('threadBrief.settings.title')}</h3>
                {isSaving && <span className="text-[11px] text-muted-foreground">{t('common.saving')}</span>}
                <Button
                    size="sm"
                    variant="ghost"
                    className="ml-auto h-6 gap-1 px-2 text-xs text-muted-foreground"
                    onClick={() => data?.defaults && save(data.defaults)}
                >
                    <RotateCcw size={11} />
                    {t('threadBrief.settings.reset')}
                </Button>
            </div>
            <p className="mb-3 text-xs text-muted-foreground">{t('threadBrief.settings.description')}</p>

            <div className="space-y-3">
                <label className="flex items-start gap-2">
                    <Switch checked={draft.enabled} onCheckedChange={v => save({ ...draft, enabled: v })} />
                    <span className="text-xs">
                        <span className="text-foreground">{t('threadBrief.settings.enabled')}</span>
                        <span className="block text-muted-foreground">{t('threadBrief.settings.enabledHint')}</span>
                    </span>
                </label>

                <label className="flex items-start gap-2">
                    <Switch checked={draft.autoTodo} disabled={!draft.enabled} onCheckedChange={v => save({ ...draft, autoTodo: v })} />
                    <span className="text-xs">
                        <span className="text-foreground">{t('threadBrief.settings.autoTodo')}</span>
                        <span className="block text-muted-foreground">{t('threadBrief.settings.autoTodoHint')}</span>
                    </span>
                </label>

                <label className="flex items-start gap-2">
                    <Switch checked={draft.projectSuggestions} disabled={!draft.enabled} onCheckedChange={v => save({ ...draft, projectSuggestions: v })} />
                    <span className="text-xs">
                        <span className="text-foreground">{t('threadBrief.settings.projectSuggestions')}</span>
                        <span className="block text-muted-foreground">{t('threadBrief.settings.projectSuggestionsHint')}</span>
                    </span>
                </label>

                <div className="flex flex-wrap items-center gap-3">
                    <span className="w-20 shrink-0 text-xs text-muted-foreground">{t('threadBrief.settings.budget')}</span>
                    {numberField(t('threadBrief.settings.minUserTurns'), draft.minUserTurns, n => setDraft({ ...draft, minUserTurns: n }), 1)}
                    {numberField(t('threadBrief.settings.minNewChars'), draft.minNewChars, n => setDraft({ ...draft, minNewChars: n }))}
                </div>

                <div className="flex flex-wrap items-center gap-3">
                    <span className="w-20 shrink-0 text-xs text-muted-foreground">{t('threadBrief.settings.cluster')}</span>
                    {numberField(t('threadBrief.settings.clusterThreads'), draft.cluster.threads, n =>
                        setDraft({ ...draft, cluster: { ...draft.cluster, threads: n } })
                    )}
                    {numberField(t('threadBrief.settings.clusterSpread'), draft.cluster.spread, n =>
                        setDraft({ ...draft, cluster: { ...draft.cluster, spread: n } })
                    )}
                </div>
                <p className="text-[11px] text-muted-foreground">{t('threadBrief.settings.clusterHint')}</p>
            </div>
        </Card>
    );
}
