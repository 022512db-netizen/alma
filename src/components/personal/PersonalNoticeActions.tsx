/**
 * Approve / decline under a personal-agent approval notice in the main
 * conversation. The notice text says what is held; this row records the
 * user's answer. Once decided, the server rewrites the notice's metadata
 * (message_updated), and the row turns into a one-line status.
 */

import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { personalApiClient } from '@/services';
import type { PersonalNoticeMeta } from '@/services';

export function PersonalNoticeActions({ meta }: { meta: PersonalNoticeMeta }) {
    const { t } = useI18n();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    if (meta.type !== 'approval' || !meta.approvalId) return null;

    if (meta.status && meta.status !== 'pending') {
        const label =
            meta.status === 'approved'
                ? t('personal.notice.approved', 'Approved. The run is continuing.')
                : meta.status === 'denied'
                  ? t('personal.notice.denied', 'Declined.')
                  : t('personal.notice.expired', 'This request expired.');
        return <div className="mt-2 text-xs text-muted-foreground">{label}</div>;
    }

    const decide = async (decision: 'approve' | 'deny') => {
        setBusy(true);
        setError(null);
        try {
            await personalApiClient.decide(meta.approvalId!, decision);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    };

    return (
        <div className="mt-3 flex items-center gap-2">
            <Button size="sm" disabled={busy} onClick={() => void decide('approve')}>
                {t('personal.notice.approve', 'Approve')}
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onClick={() => void decide('deny')}>
                {t('personal.notice.deny', 'Decline')}
            </Button>
            {error && <span className="text-xs text-destructive">{error}</span>}
        </div>
    );
}
