import { useEffect } from 'react';
import { useLocation, useNavigate, useNavigationType } from 'react-router-dom';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useI18n } from '@/hooks';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import {
    backEntry,
    forwardEntry,
    installSamePagePushGuard,
    navigationHistory,
    threadIdOfPath,
    useNavigationHistory,
    type HistoryEntry,
} from '@/lib/navigationHistory';
import type { ChatThread } from '@/lib/newChatThreads';
import { cn } from '@/lib/utils';

/**
 * Feeds the router's navigations into the history ledger and answers the
 * back/forward requests (shortcut events, mouse side buttons). Mount once
 * inside the router, for the main window only.
 */
export function NavigationHistoryRecorder() {
    const location = useLocation();
    const type = useNavigationType();
    const navigate = useNavigate();

    useEffect(() => installSamePagePushGuard(), []);

    useEffect(() => {
        navigationHistory.record(type, { key: location.key, path: location.pathname + location.search + location.hash }, window.history.length);
    }, [type, location.key, location.pathname, location.search, location.hash]);

    useEffect(() => {
        const back = () => {
            if (backEntry(navigationHistory.get())) navigate(-1);
        };
        const forward = () => {
            if (forwardEntry(navigationHistory.get())) navigate(1);
        };
        // Mouse side buttons, the way every browser reads them.
        const onMouseUp = (e: MouseEvent) => {
            if (e.button === 3) back();
            else if (e.button === 4) forward();
        };
        window.addEventListener('app:historyBack', back);
        window.addEventListener('app:historyForward', forward);
        window.addEventListener('mouseup', onMouseUp);
        return () => {
            window.removeEventListener('app:historyBack', back);
            window.removeEventListener('app:historyForward', forward);
            window.removeEventListener('mouseup', onMouseUp);
        };
    }, [navigate]);

    return null;
}

/**
 * ← → in the title-bar chrome. Disabled at either end of the ledger like a
 * browser's, and the tooltip names the thread it would land on so the
 * arrow is not a blind jump.
 */
export function HistoryNavButtons({
    threads,
    shortcuts,
    className,
}: {
    threads: ChatThread[];
    shortcuts: { back?: string; forward?: string };
    className?: string;
}) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const ledger = useNavigationHistory();
    const back = backEntry(ledger);
    const forward = forwardEntry(ledger);
    const currentThreadId = threadIdOfPath(location.pathname);

    const labelFor = (dir: 'back' | 'forward', entry: HistoryEntry | null) => {
        const plain = t(dir === 'back' ? 'chat.historyBack' : 'chat.historyForward');
        if (!entry) return plain;
        const id = threadIdOfPath(entry.path);
        if (!id || id === currentThreadId) return plain;
        const title = threads.find(th => th.id === id)?.title;
        if (!title) return plain;
        return t(dir === 'back' ? 'chat.historyBackTo' : 'chat.historyForwardTo', { title: title === 'New Chat' ? t('chat.newChat') : title });
    };

    const button = (dir: 'back' | 'forward') => {
        const entry = dir === 'back' ? back : forward;
        const label = labelFor(dir, entry);
        const shortcut = dir === 'back' ? shortcuts.back : shortcuts.forward;
        const Icon = dir === 'back' ? ChevronLeft : ChevronRight;
        return (
            <Tooltip>
                <TooltipTrigger asChild>
                    <Button
                        variant="ghost"
                        size="icon"
                        disabled={!entry}
                        onClick={() => navigate(dir === 'back' ? -1 : 1)}
                        className="opacity-60 transition-opacity duration-200 hover:opacity-100 disabled:opacity-20"
                        aria-label={label}
                    >
                        <Icon size={15} />
                    </Button>
                </TooltipTrigger>
                {entry && (
                    <TooltipContent side="bottom">
                        <div className="flex items-center gap-2">
                            <span className="max-w-[240px] truncate">{label}</span>
                            {shortcut && <span className="rounded bg-muted/50 px-1.5 py-0.5 font-mono text-ui-2xs text-muted-foreground">{shortcut}</span>}
                        </div>
                    </TooltipContent>
                )}
            </Tooltip>
        );
    };

    return (
        <div className={cn('flex items-center', className)}>
            {button('back')}
            {button('forward')}
        </div>
    );
}
