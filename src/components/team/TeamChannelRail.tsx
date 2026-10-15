import { useState } from 'react';
import { Archive, ChevronRight, MessageSquareText, Plus } from 'lucide-react';
import { useI18n } from '@/hooks';
import { teamApiClient, type TeamChannel } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';

/**
 * 频道列表 — the left column: the team's name, then every channel as one
 * word. The organizer adds a channel inline at the bottom of the list, the
 * way a new item is added anywhere else in Alma; nobody opens a dialog.
 * Threads the organizer shared from their own sidebar sit in a second
 * group below — same rows, a thread glyph instead of "#". Archived
 * channels (discussion closed, history kept) fold into a last group that
 * opens on demand, so a finished topic stops taking room but is never lost.
 */
export function TeamChannelRail({
    teamName,
    channels,
    selected,
    canCreate,
    onSelect,
    onChanged,
}: {
    teamName: string;
    channels: TeamChannel[];
    selected: string | null;
    canCreate: boolean;
    onSelect: (threadId: string) => void;
    onChanged: () => void;
}) {
    const { t } = useI18n();
    const live = channels.filter(c => !c.archivedAt);
    const plain = live.filter(c => c.kind !== 'thread');
    const shared = live.filter(c => c.kind === 'thread');
    const archived = channels.filter(c => c.archivedAt);
    // Opens on its own when the selected channel is archived, so the row the
    // user is reading is never hidden from them.
    const [archivedOpen, setArchivedOpen] = useState(false);
    const showArchived = archivedOpen || archived.some(c => c.threadId === selected);
    const [adding, setAdding] = useState(false);
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);
    const create = async () => {
        const n = name.trim();
        if (!n || busy) return;
        setBusy(true);
        try {
            const r = await teamApiClient.createChannel(n);
            setName('');
            setAdding(false);
            onChanged();
            onSelect(r.channel.threadId);
        } finally {
            setBusy(false);
        }
    };
    return (
        <nav aria-label={t('team.rail.channels')} className="flex w-52 shrink-0 flex-col border-r border-border/60">
            <div className="flex h-11 shrink-0 items-center px-4 text-sm font-medium">
                <span className="truncate">{teamName}</span>
            </div>
            <div className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-2 pb-3">
                <div className="px-2 pb-0.5 pt-2 text-[11px] text-muted-foreground">{t('team.rail.channels')}</div>
                {plain.map(c => (
                    <ChannelRow key={c.threadId} channel={c} active={c.threadId === selected} onSelect={onSelect} />
                ))}
                {canCreate &&
                    (adding ? (
                        <form
                            className="flex h-7 shrink-0 items-center gap-1.5 rounded-md bg-muted/50 px-2 text-sm"
                            onSubmit={e => {
                                e.preventDefault();
                                void create();
                            }}
                        >
                            <span className="shrink-0 text-muted-foreground/60">#</span>
                            <input
                                autoFocus
                                value={name}
                                onChange={e => setName(e.target.value.replace(/\s+/g, '-').toLowerCase())}
                                onBlur={() => {
                                    if (!name.trim()) setAdding(false);
                                }}
                                onKeyDown={e => {
                                    if (e.key === 'Escape') {
                                        setName('');
                                        setAdding(false);
                                    }
                                }}
                                placeholder={t('team.rail.newChannelPlaceholder')}
                                spellCheck={false}
                                aria-label={t('team.rail.newChannelName')}
                                disabled={busy}
                                className="min-w-0 flex-1 bg-transparent p-0 text-sm leading-7 text-foreground outline-none placeholder:text-muted-foreground/50"
                            />
                        </form>
                    ) : (
                        <button
                            type="button"
                            onClick={() => setAdding(true)}
                            className="flex h-7 w-full shrink-0 items-center gap-1.5 rounded-md px-2 text-sm text-muted-foreground/70 transition-colors hover:bg-muted/50 hover:text-foreground"
                        >
                            <Plus size={13} className="shrink-0" />
                            <span className="flex-1 text-left">{t('team.rail.addChannel')}</span>
                        </button>
                    ))}
                {shared.length > 0 && (
                    <>
                        <div className="px-2 pb-0.5 pt-4 text-[11px] text-muted-foreground">{t('team.rail.sharedThreads')}</div>
                        {shared.map(c => (
                            <ChannelRow key={c.threadId} channel={c} active={c.threadId === selected} onSelect={onSelect} />
                        ))}
                    </>
                )}
                {archived.length > 0 && (
                    <>
                        <button
                            type="button"
                            aria-expanded={showArchived}
                            data-testid="team-archived-toggle"
                            onClick={() => setArchivedOpen(!showArchived)}
                            className="mt-4 flex h-5 w-full items-center gap-1 rounded-md px-2 text-[11px] text-muted-foreground transition-colors hover:text-foreground"
                        >
                            <ChevronRight size={11} className={cn('shrink-0 transition-transform', showArchived && 'rotate-90')} />
                            <span className="flex-1 text-left">{t('team.rail.archived')}</span>
                            <span className="tabular-nums text-muted-foreground/70">{archived.length}</span>
                        </button>
                        {showArchived && archived.map(c => <ChannelRow key={c.threadId} channel={c} active={c.threadId === selected} onSelect={onSelect} />)}
                    </>
                )}
            </div>
        </nav>
    );
}

function ChannelRow({ channel: c, active, onSelect }: { channel: TeamChannel; active: boolean; onSelect: (threadId: string) => void }) {
    const { t } = useI18n();
    return (
        <button
            type="button"
            aria-current={active ? 'page' : undefined}
            onClick={() => onSelect(c.threadId)}
            className={cn(
                'flex h-7 w-full shrink-0 items-center gap-1.5 rounded-md px-2 text-sm transition-colors',
                active ? 'bg-muted text-foreground' : 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'
            )}
        >
            {c.archivedAt ? (
                <Archive size={13} className={cn('shrink-0', active ? 'text-muted-foreground' : 'text-muted-foreground/60')} />
            ) : c.kind === 'thread' ? (
                <MessageSquareText size={13} className={cn('shrink-0', active ? 'text-muted-foreground' : 'text-muted-foreground/60')} />
            ) : (
                <span className={cn('shrink-0', active ? 'text-muted-foreground' : 'text-muted-foreground/60')}>#</span>
            )}
            <span className="min-w-0 flex-1 truncate text-left">{c.name}</span>
            {c.generating && <span aria-label={t('team.common.almaAnswering')} className="size-1.5 shrink-0 rounded-full bg-foreground/60" />}
        </button>
    );
}
