import { useCallback, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import { Lock, Users } from 'lucide-react';
import { toast } from 'sonner';
import { ChatLayout } from '@/components/ChatLayout';
import { StandaloneThreadPane } from '@/components/ChatSplitHost';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { useThreads } from '@/hooks/useThreads';
import { cn } from '@/lib/utils';
import { Chat } from '@/pages/Chat';
import { teamApiClient } from '@/services/teamApiClient';

const MIN_PANE_PX = 320;
const MIN_TEAM_PX = 360;

// One element for the module's lifetime, so the pane's ChatLayout is not
// re-rendered by every Team page update.
const PRIVATE_CHAT_TREE = (
    <ChatLayout>
        <Chat />
    </ChatLayout>
);

/**
 * A conversation of the user's own beside the team channel (Been: "work on
 * my own thing on one side, then decide to pull it over to the team"). It is
 * private — nothing in it reaches members — until the organizer shares it,
 * which turns it into a "Shared threads" channel like the sidebar's
 * "Share with team" does.
 */
export function TeamPrivatePane({
    threadId,
    width,
    onResize,
    onClose,
    canShare,
    onShared,
}: {
    threadId: string;
    width: number;
    onResize: (width: number) => void;
    onClose: () => void;
    /** Only the organizer can share a thread with the team. */
    canShare: boolean;
    onShared: (threadId: string) => void;
}) {
    const { t } = useI18n();
    const { threads } = useThreads(true);
    const shared = !!threads.find(thread => thread.id === threadId)?.metadata?.teamShared;
    const [sharing, setSharing] = useState(false);
    const [resizing, setResizing] = useState(false);
    const paneRef = useRef<HTMLDivElement | null>(null);

    const share = useCallback(async () => {
        setSharing(true);
        try {
            await teamApiClient.shareThread(threadId);
            onShared(threadId);
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setSharing(false);
        }
    }, [threadId, onShared]);

    const onDividerPointerDown = useCallback(
        (e: ReactPointerEvent<HTMLDivElement>) => {
            if (e.button !== 0) return;
            const pane = paneRef.current;
            const row = pane?.parentElement;
            if (!pane || !row) return;
            e.preventDefault();
            setResizing(true);
            const right = row.getBoundingClientRect().right;
            const max = Math.max(MIN_PANE_PX, row.getBoundingClientRect().width - MIN_TEAM_PX);
            const move = (ev: PointerEvent) => onResize(Math.min(max, Math.max(MIN_PANE_PX, right - ev.clientX)));
            const up = () => {
                setResizing(false);
                window.removeEventListener('pointermove', move);
                window.removeEventListener('pointerup', up);
                window.removeEventListener('pointercancel', up);
            };
            window.addEventListener('pointermove', move);
            window.addEventListener('pointerup', up);
            window.addEventListener('pointercancel', up);
        },
        [onResize]
    );

    const actions = shared ? (
        <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
            <Users className="size-3.5" />
            {t('team.privatePane.sharedWithTeam')}
        </span>
    ) : (
        <>
            <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground" title={t('team.privatePane.onlyYouHint')}>
                <Lock className="size-3" />
                {t('team.privatePane.onlyYou')}
            </span>
            {canShare && (
                <Button variant="ghost" size="sm" className="h-7 shrink-0 gap-1.5 px-2 text-xs" disabled={sharing} onClick={() => void share()}>
                    <Users className="size-3.5" />
                    {t('team.privatePane.shareWithTeam')}
                </Button>
            )}
        </>
    );

    return (
        <div
            ref={paneRef}
            data-testid="team-private-pane"
            className={cn('relative flex h-full min-h-0 shrink', resizing && 'select-none')}
            style={{ width, minWidth: MIN_PANE_PX }}
        >
            <div
                role="separator"
                aria-orientation="vertical"
                onPointerDown={onDividerPointerDown}
                className={cn(
                    'relative z-20 w-px flex-none cursor-col-resize select-none',
                    resizing ? 'bg-primary/60' : 'bg-border transition-colors hover:bg-primary/40'
                )}
            >
                {/* Wider hit area than the hairline it draws. */}
                <div className="absolute -left-1 -right-1 bottom-0 top-0" />
            </div>
            <div className="min-h-0 min-w-0 flex-1">
                <StandaloneThreadPane threadId={threadId} onClose={onClose} actions={actions} headerClassName="h-11 pl-5 pr-3">
                    {PRIVATE_CHAT_TREE}
                </StandaloneThreadPane>
            </div>
            {resizing && <div className="fixed inset-0 z-50 cursor-col-resize" />}
        </div>
    );
}
