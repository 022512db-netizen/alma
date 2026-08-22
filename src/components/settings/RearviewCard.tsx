import { useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Milestone, Snowflake, Loader2 } from 'lucide-react';
import { useI18n } from '@/hooks';

let cachedBase: string | null = null;
async function apiBase(): Promise<string> {
    if (cachedBase) return cachedBase;
    try {
        const info = await window.apiServer?.getInfo();
        if (info?.baseURL) cachedBase = info.baseURL;
    } catch {
        /* fall through */
    }
    if (!cachedBase) cachedBase = `http://localhost:${import.meta.env.VITE_API_PORT || 23001}`;
    return cachedBase;
}

interface RearviewStatus {
    count: number;
    lastMilestone: number;
    nextMilestone: number | null;
    pendingMilestoneAck: boolean;
}

interface RearviewEntryRow {
    i: string;
    t: string;
    c: string;
    m: string;
}

/**
 * 倒后镜 card: ledger size, milestone red dot, recent trails, freeze button.
 * Read-only by design — there is no upload path anywhere; a frozen snapshot
 * is a plain-text file the user reviews and shares (or not) themselves.
 */
export function RearviewCard() {
    const { t } = useI18n();
    const { data: status, mutate } = useSWR<RearviewStatus>(
        'rearview-status',
        async () => fetch(`${await apiBase()}/api/rearview/status`).then(r => r.json()),
        {
            revalidateOnFocus: false,
            dedupingInterval: 5000,
        }
    );
    const { data: recent } = useSWR<{ entries: RearviewEntryRow[] }>(
        'rearview-recent',
        async () => fetch(`${await apiBase()}/api/rearview/entries?limit=5`).then(r => r.json()),
        { revalidateOnFocus: false, dedupingInterval: 5000 }
    );
    const [isFreezing, setIsFreezing] = useState(false);
    const [frozenPath, setFrozenPath] = useState<string | null>(null);

    const handleFreeze = async () => {
        setIsFreezing(true);
        setFrozenPath(null);
        try {
            const r = await fetch(`${await apiBase()}/api/rearview/freeze`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
            const data = await r.json();
            if (data.path) setFrozenPath(data.path);
            mutate();
        } finally {
            setIsFreezing(false);
        }
    };

    return (
        <Card className="p-6">
            <div className="mb-1 flex items-center gap-2">
                <Milestone size={18} />
                <h3 className="text-lg font-medium">{t('settings.data.rearview.title')}</h3>
                {status?.pendingMilestoneAck && <span className="size-2 rounded-full bg-red-500" aria-label="milestone" />}
                {status && (
                    <Badge variant="secondary" className="text-xs">
                        {t('settings.data.rearview.count', { count: status.count })}
                    </Badge>
                )}
            </div>
            <p className="mb-3 text-xs text-muted-foreground">{t('settings.data.rearview.description')}</p>
            {recent?.entries && recent.entries.length > 0 && (
                <div className="mb-3 space-y-0.5 rounded-md bg-muted/40 p-2 font-mono text-[11px] leading-relaxed text-muted-foreground">
                    {recent.entries.map(e => (
                        <div key={e.i} className="truncate">
                            {e.t} {e.c} {e.m}
                        </div>
                    ))}
                </div>
            )}
            <div className="flex items-center gap-2">
                <Button size="sm" variant="outline" onClick={handleFreeze} disabled={isFreezing || !status?.count}>
                    {isFreezing ? <Loader2 size={14} className="mr-1.5 animate-spin" /> : <Snowflake size={14} className="mr-1.5" />}
                    {t('settings.data.rearview.freeze')}
                </Button>
                <span className="text-xs text-muted-foreground">{t('settings.data.rearview.freezeHint')}</span>
            </div>
            {frozenPath && <p className="mt-2 break-all font-mono text-[11px] text-emerald-600">{frozenPath}</p>}
        </Card>
    );
}
