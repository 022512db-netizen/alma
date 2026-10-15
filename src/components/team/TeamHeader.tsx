import { useEffect, useState, type KeyboardEvent } from 'react';
import { Archive, ArchiveRestore, Loader2, Search, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import type { TeamChannel, TeamMembers, TeamStatus } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';
import { PersonAvatar } from './TeamAvatar';

/**
 * The line above the channel: which channel, whether we are connected, a
 * search box over the whole team's history, and the members toggle. The
 * channel list and the team name live in the rail — nothing is repeated.
 * The organizer also closes (archives) or reopens the channel from here.
 */
export function TeamHeader({
    status,
    channel,
    members,
    membersOpen,
    onToggleMembers,
    search,
    onSearch,
    onArchive,
}: {
    status: TeamStatus;
    channel: TeamChannel | null;
    members: TeamMembers | undefined;
    membersOpen: boolean;
    onToggleMembers: () => void;
    /** The active search, or null while reading a channel. */
    search: string | null;
    onSearch: (query: string | null) => void;
    /** Organizer only: archive (true) or reopen (false) the current channel. */
    onArchive?: (archived: boolean) => void;
}) {
    const { t } = useI18n();
    const connection =
        status.mode === 'member' && status.client.state !== 'connected'
            ? status.client.state === 'error'
                ? (status.client.lastError ?? t('team.header.disconnected'))
                : t('team.header.reconnecting')
            : null;
    const people = [
        { name: members?.organizer.name ?? status.host.name, avatar: members?.organizer.avatar ?? status.host.avatar },
        ...(members?.members ?? []).filter(m => m.status === 'active').map(m => ({ name: m.name, avatar: m.avatar })),
    ];

    return (
        <div className="flex h-11 shrink-0 items-center gap-3 px-5 text-sm">
            <span className="truncate font-medium">{channel ? (channel.kind === 'thread' ? channel.name : `#${channel.name}`) : '…'}</span>
            {channel?.archivedAt && <span className="shrink-0 text-xs text-muted-foreground">{t('team.header.archived')}</span>}
            {connection && (
                <span className="flex items-center gap-1.5 text-muted-foreground">
                    <Loader2 size={11} className="animate-spin" />
                    {connection}
                </span>
            )}
            <span className="flex-1" />
            <SearchBox value={search} onSearch={onSearch} />
            {onArchive && channel && (
                <Button
                    variant="ghost"
                    size="icon-xs"
                    data-testid="team-archive-toggle"
                    aria-label={channel.archivedAt ? t('team.header.reopenChannel') : t('team.header.archiveChannel')}
                    title={channel.archivedAt ? t('team.header.reopenChannel') : t('team.header.archiveChannelHint')}
                    className="text-muted-foreground hover:text-foreground"
                    onClick={() => onArchive(!channel.archivedAt)}
                >
                    {channel.archivedAt ? <ArchiveRestore size={13} /> : <Archive size={13} />}
                </Button>
            )}
            <button
                type="button"
                aria-pressed={membersOpen}
                aria-label={membersOpen ? t('team.header.hideMembers') : t('team.header.showMembers')}
                title={membersOpen ? t('team.header.hideMembers') : t('team.header.showMembers')}
                onClick={onToggleMembers}
                className={cn(
                    'flex h-7 items-center gap-1.5 rounded-md px-1.5 text-xs transition-colors hover:bg-muted/50',
                    membersOpen ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                )}
            >
                <span className="flex items-center">
                    {people.slice(0, 3).map((p, i) => (
                        <PersonAvatar
                            key={`${p.name}-${i}`}
                            name={p.name}
                            avatar={p.avatar}
                            size={18}
                            className={cn('ring-2 ring-background', i > 0 && '-ml-1.5')}
                        />
                    ))}
                </span>
                {people.length}
            </button>
        </div>
    );
}

function SearchBox({ value, onSearch }: { value: string | null; onSearch: (query: string | null) => void }) {
    const { t } = useI18n();
    const [text, setText] = useState(value ?? '');
    useEffect(() => {
        if (value === null) setText('');
    }, [value]);
    const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === 'Enter') {
            e.preventDefault();
            const q = text.trim();
            onSearch(q ? q : null);
        } else if (e.key === 'Escape') {
            e.preventDefault();
            setText('');
            onSearch(null);
            (e.target as HTMLInputElement).blur();
        }
    };
    return (
        <label
            className={cn(
                'flex h-7 w-56 items-center gap-1.5 rounded-md border border-transparent bg-muted/50 px-2 text-xs transition-colors focus-within:border-border focus-within:bg-background',
                value !== null && 'border-border bg-background'
            )}
        >
            <Search size={12} className="shrink-0 text-muted-foreground" />
            <input
                value={text}
                onChange={e => setText(e.target.value)}
                onKeyDown={onKeyDown}
                placeholder={t('team.header.searchMessages')}
                spellCheck={false}
                aria-label={t('team.header.searchMessages')}
                className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground/70"
            />
            {(text || value !== null) && (
                <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t('team.header.clearSearch')}
                    className="-mr-1 text-muted-foreground"
                    onClick={() => {
                        setText('');
                        onSearch(null);
                    }}
                >
                    <X size={11} />
                </Button>
            )}
        </label>
    );
}
