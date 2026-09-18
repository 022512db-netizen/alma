import { useEffect } from 'react';
import useSWR from 'swr';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { teamApiClient, type TeamStatus } from '@/services/teamApiClient';

/**
 * "Am I hosting a team right now?" — the one bit the rest of the app needs
 * to decide whether team affordances (share this thread…) exist at all.
 * Shares the 'team-status' SWR key with the Team page and settings, and
 * follows the host's start/stop through the team_status broadcast so the
 * sidebar never shows a stale menu item.
 */
export function useTeamHosting(): { hosting: boolean; status: TeamStatus | undefined } {
    const { data: status, mutate } = useSWR<TeamStatus>('team-status', () => teamApiClient.getStatus(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });
    useEffect(
        () =>
            chatThreadManager.addListener(message => {
                if (message.type === 'team_status') void mutate();
            }),
        [mutate]
    );
    return { hosting: status?.mode === 'host' && !!status.host?.running, status };
}
