import { useState } from 'react';
import { Loader2, UserPlus, UserRoundCheck } from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { peopleApiClient } from '@/services/peopleApiClient';
import { useI18n } from '@/hooks';
import { usePeopleRecords } from '@/hooks/usePeopleRecords';
import { cn } from '@/lib/utils';

/**
 * One click turns a team member into a person record on this machine (tester
 * request). A member who already is one shows a quiet check instead — the
 * record is theirs to edit under Settings → People, not here. Hidden until the
 * row is hovered, like the other row actions.
 */
export function SavePersonButton({ memberId, name, className }: { memberId: string; name: string; className?: string }) {
    const { t } = useI18n();
    const { data: people, mutate } = usePeopleRecords();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const saved = people?.some(p => p.frontmatter.team_member_id === memberId || p.name === name) ?? false;

    if (saved) {
        return (
            <Tooltip>
                <TooltipTrigger asChild>
                    <span
                        data-testid="team-member-person-saved"
                        className={cn('inline-flex text-muted-foreground/70', className)}
                        aria-label={t('team.savePerson.inPeople')}
                    >
                        <UserRoundCheck size={13} />
                    </span>
                </TooltipTrigger>
                <TooltipContent side="left">{t('team.savePerson.inPeople')}</TooltipContent>
            </Tooltip>
        );
    }
    return (
        <Tooltip>
            <TooltipTrigger asChild>
                <button
                    type="button"
                    data-testid="team-member-save-person"
                    disabled={busy}
                    aria-label={t('team.savePerson.saveToPeople')}
                    className={cn(
                        'inline-flex rounded-sm text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100 disabled:opacity-100',
                        error && 'text-destructive opacity-100',
                        className
                    )}
                    onClick={async () => {
                        if (busy) return;
                        setBusy(true);
                        setError(null);
                        try {
                            await peopleApiClient.fromTeamMember(memberId);
                            await mutate();
                        } catch (err) {
                            setError(err instanceof Error ? err.message : String(err));
                        } finally {
                            setBusy(false);
                        }
                    }}
                >
                    {busy ? <Loader2 size={13} className="animate-spin" /> : <UserPlus size={13} />}
                </button>
            </TooltipTrigger>
            <TooltipContent side="left">{error ?? t('team.savePerson.saveToPeople')}</TooltipContent>
        </Tooltip>
    );
}
