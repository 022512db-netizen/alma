/**
 * Approve / decline under a personal-agent approval notice in the main
 * conversation. The notice text says in one line what is held; the whole
 * call opens from "Details" here. This row records the user's answer. Once
 * decided, the server rewrites the notice's metadata (message_updated), and
 * the buttons turn into a one-line status.
 */

import { ChevronRight } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { personalApiClient } from '@/services';
import type { PersonalNoticeMeta } from '@/services';

export function PersonalNoticeActions({ meta }: { meta: PersonalNoticeMeta }) {
    const { t } = useI18n();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [open, setOpen] = useState(false);
    if (meta.type !== 'approval' || !meta.approvalId) return null;

    const details = meta.action ? (
        <div className="mt-2">
            <button
                type="button"
                aria-expanded={open}
                onClick={() => setOpen(v => !v)}
                className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
            >
                <ChevronRight className={cn('size-3 transition-transform', open && 'rotate-90')} />
                {t('personal.notice.details', 'Details')}
            </button>
            {open && (
                <pre
                    data-testid="personal-notice-action"
                    className="mt-1.5 max-h-60 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-xs break-all whitespace-pre-wrap"
                >
                    {meta.action}
                </pre>
            )}
        </div>
    ) : null;

    if (meta.status && meta.status !== 'pending') {
        const label =
            meta.status === 'approved'
                ? t('personal.notice.approved', 'Approved. The run is continuing.')
                : meta.status === 'denied'
                  ? t('personal.notice.denied', 'Declined.')
                  : t('personal.notice.expired', 'This request expired.');
        return (
            <>
                {details}
                <div className="mt-2 text-xs text-muted-foreground">{label}</div>
            </>
        );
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
        <>
            {details}
            <div className="mt-3 flex items-center gap-2">
                <Button size="sm" disabled={busy} onClick={() => void decide('approve')}>
                    {t('personal.notice.approve', 'Approve')}
                </Button>
                <Button size="sm" variant="outline" disabled={busy} onClick={() => void decide('deny')}>
                    {t('personal.notice.deny', 'Decline')}
                </Button>
                {error && <span className="text-xs text-destructive">{error}</span>}
            </div>
        </>
    );
}
