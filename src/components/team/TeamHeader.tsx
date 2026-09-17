import { useState } from 'react';
import useSWR from 'swr';
import { Check, ChevronDown, Loader2, Plus } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Input } from '@/components/ui/input';
import { teamApiClient, type TeamChannel, type TeamStatus } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';
import { PersonAvatar, PresenceDot } from './TeamAvatar';

/**
 * The line above the channel: which channel, whose team, who is here. Every
 * control is a word with its disclosure right after it — nothing parked at the
 * right edge.
 */
export function TeamHeader({
    status,
    channels,
    channel,
    onSelectChannel,
    onChannelsChanged,
}: {
    status: TeamStatus;
    channels: TeamChannel[];
    channel: TeamChannel | null;
    onSelectChannel: (threadId: string) => void;
    onChannelsChanged: () => void;
}) {
    const isHost = status.mode === 'host';
    const teamName = isHost ? status.host.name : (status.client.teamName ?? 'Team');
    const connection =
        status.mode === 'member' && status.client.state !== 'connected'
            ? status.client.state === 'error'
                ? (status.client.lastError ?? 'disconnected')
                : 'reconnecting…'
            : null;

    return (
        <div className="flex h-11 shrink-0 items-center gap-3 px-6 text-sm">
            <ChannelSwitcher channels={channels} channel={channel} canCreate={isHost} onSelect={onSelectChannel} onChanged={onChannelsChanged} />
            <span className="text-muted-foreground/50">·</span>
            <span className="truncate text-muted-foreground">{teamName}</span>
            <span className="text-muted-foreground/50">·</span>
            {connection ? (
                <span className="flex items-center gap-1.5 text-muted-foreground">
                    <Loader2 size={11} className="animate-spin" />
                    {connection}
                </span>
            ) : (
                <PresenceDisclosure status={status} />
            )}
        </div>
    );
}

function ChannelSwitcher({
    channels,
    channel,
    canCreate,
    onSelect,
    onChanged,
}: {
    channels: TeamChannel[];
    channel: TeamChannel | null;
    canCreate: boolean;
    onSelect: (threadId: string) => void;
    onChanged: () => void;
}) {
    const [open, setOpen] = useState(false);
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);
    const label = channel ? `#${channel.name}` : '…';
    if (channels.length <= 1 && !canCreate) return <span className="font-medium">{label}</span>;
    const create = async () => {
        const n = name.trim();
        if (!n || busy) return;
        setBusy(true);
        try {
            const r = await teamApiClient.createChannel(n);
            setName('');
            onChanged();
            onSelect(r.channel.threadId);
            setOpen(false);
        } finally {
            setBusy(false);
        }
    };
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <button type="button" className="inline-flex items-center gap-1 font-medium transition-colors hover:text-foreground/80">
                    {label}
                    <ChevronDown size={12} className="text-muted-foreground" />
                </button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-56 p-1">
                {channels.map(c => (
                    <button
                        key={c.threadId}
                        type="button"
                        onClick={() => {
                            onSelect(c.threadId);
                            setOpen(false);
                        }}
                        className={cn(
                            'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted',
                            c.threadId === channel?.threadId ? 'text-foreground' : 'text-muted-foreground'
                        )}
                    >
                        <span className="flex-1 truncate text-left">#{c.name}</span>
                        {c.threadId === channel?.threadId && <Check size={12} />}
                    </button>
                ))}
                {canCreate && (
                    <form
                        className="mt-1 flex items-center gap-1 border-t border-border/60 px-1 pt-1.5"
                        onSubmit={e => {
                            e.preventDefault();
                            void create();
                        }}
                    >
                        <Plus size={12} className="shrink-0 text-muted-foreground" />
                        <Input
                            value={name}
                            onChange={e => setName(e.target.value)}
                            placeholder="new channel"
                            className="h-7 border-none bg-transparent px-1 text-sm shadow-none focus-visible:ring-0"
                            spellCheck={false}
                        />
                    </form>
                )}
            </PopoverContent>
        </Popover>
    );
}

/** "3 online" → who, with an invite link for the organizer. */
function PresenceDisclosure({ status }: { status: TeamStatus }) {
    const [open, setOpen] = useState(false);
    const isHost = status.mode === 'host';
    // Members always fetch (the count sits in the header line); faster while the list is open.
    const { data } = useSWR('team-members', () => teamApiClient.getMembers(), {
        revalidateOnFocus: false,
        refreshInterval: open ? 5000 : 30000,
        dedupingInterval: 2000,
    });
    const onlineCount = isHost ? status.host.connectedMembers.length + 1 : data ? data.members.filter(m => m.online).length + 1 : null;
    const [invite, setInvite] = useState<{ link: string | null; copied: boolean } | null>(null);
    const [busy, setBusy] = useState(false);
    const copyInvite = async () => {
        if (busy) return;
        setBusy(true);
        try {
            const inv = await teamApiClient.createInvite();
            let copied = false;
            if (inv.link) {
                try {
                    await navigator.clipboard.writeText(inv.link);
                    copied = true;
                } catch {
                    /* clipboard unavailable — the link is shown instead */
                }
            }
            setInvite({ link: inv.link, copied });
        } finally {
            setBusy(false);
        }
    };
    const rows = [
        {
            id: 'organizer',
            name: data?.organizer.name ?? (isHost ? status.host.name : (status.client.teamName ?? 'organizer')),
            online: true,
            me: isHost,
            organizer: true,
        },
        ...(data?.members ?? [])
            .filter(m => m.status === 'active')
            .map(m => ({ id: m.id, name: m.name, online: m.online, me: !isHost && m.id === status.client.memberId, organizer: false })),
    ];
    return (
        <Popover
            open={open}
            onOpenChange={o => {
                setOpen(o);
                if (!o) setInvite(null);
            }}
        >
            <PopoverTrigger asChild>
                <button type="button" className="inline-flex items-center gap-1.5 text-muted-foreground transition-colors hover:text-foreground">
                    <PresenceDot online />
                    {onlineCount === null ? 'online' : `${onlineCount} online`}
                    <ChevronDown size={12} />
                </button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-64 p-1">
                <div className="max-h-64 overflow-y-auto">
                    {rows.map(r => (
                        <div key={r.id} className="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                            <PersonAvatar name={r.name} size={22} />
                            <span className="min-w-0 truncate text-left">{r.name}</span>
                            <PresenceDot online={r.online} />
                            <span className="text-xs text-muted-foreground">
                                {r.organizer ? (r.me ? 'organizer · you' : 'organizer') : r.me ? 'you' : r.online ? '' : 'away'}
                            </span>
                        </div>
                    ))}
                    {!data && !isHost && (
                        <div className="px-2 py-1.5 text-xs text-muted-foreground">
                            <Loader2 size={11} className="mr-1 inline animate-spin" />
                            loading
                        </div>
                    )}
                </div>
                {isHost && (
                    <div className="mt-1 border-t border-border/60 px-2 pb-1 pt-2 text-xs">
                        {invite && !invite.link ? (
                            <div className="text-muted-foreground">No reachable address yet — turn on Reach from anywhere in Settings → Team.</div>
                        ) : invite ? (
                            <div className="space-y-1">
                                <div className="flex items-center gap-1.5 text-foreground">
                                    <Check size={12} />
                                    {invite.copied ? 'Invite link copied' : 'Invite link'}
                                </div>
                                <div className="truncate font-mono text-[11px] text-muted-foreground" title={invite.link ?? ''}>
                                    {invite.link}
                                </div>
                                <div className="text-muted-foreground">Single use · valid for 7 days</div>
                            </div>
                        ) : (
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => void copyInvite()}
                                className="text-muted-foreground transition-colors hover:text-foreground"
                            >
                                {busy ? 'Creating…' : 'Copy an invite link'}
                            </button>
                        )}
                    </div>
                )}
            </PopoverContent>
        </Popover>
    );
}
