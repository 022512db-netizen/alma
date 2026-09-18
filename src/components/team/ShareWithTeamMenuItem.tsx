import { Users } from 'lucide-react';
import { toast } from 'sonner';
import { ContextMenuItem } from '@/components/ui/context-menu';
import { useI18n, useTeamHosting } from '@/hooks';
import { teamApiClient } from '@/services/teamApiClient';
import type { ChatThread } from '@/types/chat';

/**
 * "Share with team" in a thread's context menu — only exists while this
 * Alma is hosting a team. Sharing registers the thread (history and all) as
 * a team channel; the thread stays here in the sidebar and the organizer
 * keeps working in it, while members read and post from the Team page.
 * The sidebar mark updates through the thread_updated broadcast.
 */
export function ShareWithTeamMenuItem({ thread }: { thread: ChatThread }) {
    const { t } = useI18n();
    const { hosting } = useTeamHosting();
    if (!hosting || thread.metadata?.isCron) return null;
    const shared = !!thread.metadata?.teamShared;
    const toggle = async () => {
        try {
            if (shared) await teamApiClient.unshareThread(thread.id);
            else await teamApiClient.shareThread(thread.id);
            toast.success(shared ? t('sidebar.contextMenu.stoppedSharingWithTeam') : t('sidebar.contextMenu.sharedWithTeam'));
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        }
    };
    return (
        <ContextMenuItem onClick={() => void toggle()} className="gap-2">
            <Users size={14} />
            {shared ? t('sidebar.contextMenu.stopSharingWithTeam') : t('sidebar.contextMenu.shareWithTeam')}
        </ContextMenuItem>
    );
}
