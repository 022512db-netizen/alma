import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation } from 'react-router-dom';
import { toast } from 'sonner';
import useSWR from 'swr';
import {
    teamApiClient,
    type TeamChannel,
    type TeamDraft,
    type TeamMembers,
    type TeamMessage,
    type TeamPolicy,
    type TeamStatus,
} from '@/services/teamApiClient';
import { useSettings } from '@/hooks/useSettings';
import { TeamLanding } from '@/components/team/TeamLanding';
import { TeamChannelRail } from '@/components/team/TeamChannelRail';
import { TeamHeader } from '@/components/team/TeamHeader';
import { TeamMembersPanel } from '@/components/team/TeamMembersPanel';
import { TeamMessages } from '@/components/team/TeamMessages';
import { TeamSearchResults } from '@/components/team/TeamSearchResults';
import { TeamComposer } from '@/components/team/TeamComposer';
import { TeamPrivatePane } from '@/components/team/TeamPrivatePane';
import { cn } from '@/lib/utils';
import { useThreadSplitDropZone } from '@/hooks/useThreadSplitDropZone';
import type { ChatSplitSide } from '@/lib/chatSplit';
import { MAX_TEAM_IMAGES, newTeamAttachment, uploadTeamImage, type TeamAttachment } from '@/components/team/teamImages';

/**
 * 团队频道 (team channel) — the left column of the concept in
 * docs/team-workspace-design.md, shipped first as its own page.
 *
 * Channels down the left, the channel in the middle, the people on the
 * right — the shape everyone already knows. Everything here is visible to
 * every member; the user's private chats are never on this page. A post is
 * text and/or images (+ reply-to), and the team's Alma answers only when
 * addressed — @alma, the ask toggle, or one of the organizer's topics.
 */

const VISIBLE_EVENTS = new Set([
    'message_added',
    'message_updated',
    'message_deleted',
    'thread_generating',
    'generation_error',
    'team_channels_changed',
    'team_members_changed',
    'team_status',
    'team_draft',
    'team_policy',
]);

const MEMBERS_OPEN_KEY = 'alma.team.membersOpen';
function readMembersOpen(): boolean {
    try {
        return localStorage.getItem(MEMBERS_OPEN_KEY) !== '0';
    } catch {
        return true;
    }
}

const PRIVATE_PANE_KEY = 'alma.team.privatePane';
interface PrivatePaneState {
    threadId: string;
    width: number;
}
function readPrivatePane(): PrivatePaneState | null {
    try {
        const parsed = JSON.parse(localStorage.getItem(PRIVATE_PANE_KEY) ?? 'null') as PrivatePaneState | null;
        return parsed && typeof parsed.threadId === 'string' && typeof parsed.width === 'number' ? parsed : null;
    } catch {
        // Unreadable or private mode: start without the pane.
        return null;
    }
}
function writePrivatePane(state: PrivatePaneState | null): void {
    try {
        if (state) localStorage.setItem(PRIVATE_PANE_KEY, JSON.stringify(state));
        else localStorage.removeItem(PRIVATE_PANE_KEY);
    } catch {
        /* private mode: the pane just is not remembered */
    }
}
const PRIVATE_PANE_DEFAULT_WIDTH = 520;
const onlyRightSide = (_threadId: string, side: ChatSplitSide) => side === 'right';

export function TeamPage() {
    const { data: status, mutate: mutateStatus } = useSWR<TeamStatus>('team-status', () => teamApiClient.getStatus(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const inTeam = status?.mode === 'host' || status?.mode === 'member';
    // An invite arriving by deep link (`alma://team/join?link=…`), see App.tsx.
    const location = useLocation();
    const joinLink = (location.state as { joinLink?: string } | null)?.joinLink ?? '';
    useEffect(() => {
        if (joinLink && inTeam) toast('You are already on a team — leave it in Settings → Team before joining another.');
    }, [joinLink, inTeam]);
    const { data: channels, mutate: mutateChannels } = useSWR<TeamChannel[]>(inTeam ? 'team-channels' : null, () => teamApiClient.getChannels(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const [selected, setSelected] = useState<string | null>(null);
    // Land on a live channel; an archived one is only read when chosen.
    const channelId = selected ?? channels?.find(c => !c.archivedAt)?.threadId ?? channels?.[0]?.threadId ?? null;
    const channel = channels?.find(c => c.threadId === channelId) ?? null;

    // Who is in the team and who is online right now — pushed by the host.
    const { data: members, mutate: mutateMembers } = useSWR<TeamMembers>(inTeam ? 'team-members' : null, () => teamApiClient.getMembers(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const [membersOpen, setMembersOpen] = useState(() => readMembersOpen() && !readPrivatePane());

    // A conversation of the user's own, dropped from the sidebar onto the
    // right edge: private until the organizer shares it with the team.
    const [privatePane, setPrivatePaneState] = useState<PrivatePaneState | null>(readPrivatePane);
    const setPrivatePane = useCallback((next: PrivatePaneState | null) => {
        setPrivatePaneState(next);
        writePrivatePane(next);
    }, []);
    // The pane takes the members panel's place while it is open (both do not
    // fit beside a usable channel), and gives it back when it closes.
    const membersHiddenForPane = useRef<boolean | null>(null);
    if (membersHiddenForPane.current === null) membersHiddenForPane.current = readMembersOpen() && !!readPrivatePane();
    const openPrivatePane = useCallback(
        (next: PrivatePaneState) => {
            setPrivatePane(next);
            setMembersOpen(open => {
                if (open) membersHiddenForPane.current = true;
                return false;
            });
        },
        [setPrivatePane]
    );
    const closePrivatePane = useCallback(() => {
        setPrivatePane(null);
        if (membersHiddenForPane.current) {
            membersHiddenForPane.current = false;
            setMembersOpen(true);
        }
    }, [setPrivatePane]);
    const resizePrivatePane = useCallback((width: number) => setPrivatePaneState(prev => (prev ? { ...prev, width } : prev)), []);
    // Persist the width once, not on every pointer move.
    useEffect(() => {
        const timer = setTimeout(() => writePrivatePane(privatePane), 300);
        return () => clearTimeout(timer);
    }, [privatePane]);
    const {
        active: paneDropActive,
        zone: paneDropZone,
        dropZoneProps: paneDropZoneProps,
    } = useThreadSplitDropZone({
        onDropThread: threadId => openPrivatePane({ threadId, width: privatePane?.width ?? PRIVATE_PANE_DEFAULT_WIDTH }),
        canOpen: onlyRightSide,
    });
    const avatars = useMemo(() => {
        const map: Record<string, string | null> = {};
        if (!members) return map;
        map[members.organizer.id] = members.organizer.avatar;
        for (const m of members.members) map[m.id] = m.avatar;
        return map;
    }, [members]);
    const toggleMembers = () => {
        membersHiddenForPane.current = false;
        setMembersOpen(o => {
            try {
                localStorage.setItem(MEMBERS_OPEN_KEY, o ? '0' : '1');
            } catch {
                /* private mode */
            }
            return !o;
        });
    };

    // Search across every channel; a hit jumps to its message.
    const [search, setSearch] = useState<string | null>(null);
    const [highlightSlot, setHighlightSlot] = useState<string | null>(null);

    const [messages, setMessages] = useState<TeamMessage[]>([]);
    const [generating, setGenerating] = useState(false);
    const [loadError, setLoadError] = useState<string | null>(null);
    const [loading, setLoading] = useState(false);
    const loadEpoch = useRef(0);

    const load = useCallback(async (id: string) => {
        const epoch = ++loadEpoch.current;
        setLoading(true);
        setLoadError(null);
        try {
            const list = await teamApiClient.getMessages(id);
            if (epoch !== loadEpoch.current) return;
            setMessages(list);
        } catch (err) {
            if (epoch !== loadEpoch.current) return;
            setLoadError(err instanceof Error ? err.message : String(err));
        } finally {
            if (epoch === loadEpoch.current) setLoading(false);
        }
    }, []);

    // Catch up without clearing the column: fetch the channel again and fold
    // in what we didn't have. Live events are the normal path, but a post
    // has to show up on the poster's own screen even when the socket to the
    // host was down at that moment (a member on a flaky relay — Windows
    // reports of "my image reached the organizer but not me until restart").
    const sync = useCallback(async (id: string) => {
        const epoch = loadEpoch.current;
        let list: TeamMessage[];
        try {
            list = await teamApiClient.getMessages(id);
        } catch {
            return;
        }
        if (epoch !== loadEpoch.current) return;
        setMessages(prev => {
            const known = new Map(prev.map(m => [m.id, m] as const));
            const fresh = list.filter(m => !known.has(m.id));
            if (fresh.length === 0) return prev;
            const byTime = (a: TeamMessage, b: TeamMessage) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime();
            return [...prev, ...fresh].sort(byTime);
        });
    }, []);

    useEffect(() => {
        if (!channelId) return;
        setMessages([]);
        setGenerating(channel?.generating ?? false);
        void load(channelId);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [channelId, load]);

    // Composer
    const [draft, setDraft] = useState('');
    const [replyTo, setReplyTo] = useState<TeamMessage | null>(null);
    // The passage a reply points at (selected in the message list); it only
    // exists alongside a reply target and goes when the target does.
    const [replyQuote, setReplyQuote] = useState<string | null>(null);
    useEffect(() => {
        if (!replyTo) setReplyQuote(null);
    }, [replyTo]);
    const [sending, setSending] = useState(false);
    const [sendError, setSendError] = useState<string | null>(null);
    const textareaRef = useRef<HTMLTextAreaElement>(null);

    // Images: previewed at once, uploaded to this machine's gallery in the
    // background; the loopback inlines them for the host on submit.
    const [attachments, setAttachments] = useState<TeamAttachment[]>([]);
    const attachmentsRef = useRef(attachments);
    attachmentsRef.current = attachments;
    const addFiles = (files: File[]) => {
        const room = MAX_TEAM_IMAGES - attachmentsRef.current.length;
        if (room <= 0) {
            setSendError(`Up to ${MAX_TEAM_IMAGES} images per post.`);
            return;
        }
        const fresh = files.slice(0, room).map(newTeamAttachment);
        if (files.length > room) setSendError(`Up to ${MAX_TEAM_IMAGES} images per post — the first ${room} were kept.`);
        setAttachments(prev => [...prev, ...fresh]);
        for (const a of fresh) {
            uploadTeamImage(a.file)
                .then(uploaded => setAttachments(prev => prev.map(x => (x.id === a.id ? { ...x, uploaded } : x))))
                .catch(err => setAttachments(prev => prev.map(x => (x.id === a.id ? { ...x, error: err instanceof Error ? err.message : String(err) } : x))));
        }
    };
    const removeAttachment = (id: string) => {
        setAttachments(prev => {
            const gone = prev.find(a => a.id === id);
            if (gone) URL.revokeObjectURL(gone.preview);
            return prev.filter(a => a.id !== id);
        });
    };
    const clearAttachments = () => {
        for (const a of attachmentsRef.current) URL.revokeObjectURL(a.preview);
        setAttachments([]);
    };
    useEffect(() => () => attachmentsRef.current.forEach(a => URL.revokeObjectURL(a.preview)), []);

    // "Ask the team's Alma" is explicit. A member with no model of their own
    // has nothing else to ask, so for them it starts on (design doc: 成员"用团队模型").
    const { settings } = useSettings();
    const hasOwnModel = Boolean(settings?.chat?.defaultModel);
    const [askTeamAlma, setAskTeamAlma] = useState<boolean | null>(null);
    // A reply to a person is addressed to that person: Alma stays out of it
    // unless asked for this one post (or the text says @alma). The standing
    // toggle above is untouched, so the next plain post behaves as before.
    const [replyAsk, setReplyAsk] = useState<boolean | null>(null);
    const replyingToPerson = replyTo !== null && replyTo.role !== 'assistant';
    useEffect(() => setReplyAsk(null), [replyTo]);
    const ask = replyingToPerson ? replyAsk === true : (askTeamAlma ?? (settings ? !hasOwnModel : false));

    // The organizer's policy: mode decides whether asking is even possible for
    // a member; topics become @ candidates. Updated live over /ws/team.
    const { data: policy, mutate: mutatePolicy } = useSWR<TeamPolicy>(inTeam ? 'team-policy' : null, () => teamApiClient.getPolicy(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const isOrganizer = status?.mode === 'host';
    // Archive = close the discussion, keep the history (Been: a topic needs an
    // end without a delete). The host fans the change out to every member.
    const setArchived = useCallback(
        async (archived: boolean) => {
            if (!channelId) return;
            try {
                const r = await teamApiClient.setChannelArchived(channelId, archived);
                await mutateChannels(prev => (prev ?? []).map(c => (c.threadId === r.channel.threadId ? { ...c, archivedAt: r.channel.archivedAt } : c)), {
                    revalidate: false,
                });
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            }
        },
        [channelId, mutateChannels]
    );
    const almaSilenced = !isOrganizer && policy?.mode === 'silent';
    // Why the last post got no answer although it asked for one (rate limit, silence).
    const [quiet, setQuiet] = useState<string | null>(null);
    // People come after the topics: an `@name` (plus a time) becomes a time
    // clue on that person's machine, so everyone but me is a candidate.
    const selfId = status?.me?.id ?? null;
    const people = useMemo(() => {
        if (!members) return [];
        return [...new Set([members.organizer, ...members.members].filter(m => m.id !== selfId).map(m => m.name))];
    }, [members, selfId]);
    const mentionables = [...(almaSilenced ? [] : ['alma']), ...(policy?.topics ?? []), ...people];

    // A time clue on this machine points back at a post in a channel (see
    // TimeCluesEntry): select the channel, scroll to and highlight the post.
    const jump = (location.state as { jump?: { threadId: string; slot: string }; nonce?: number } | null)?.jump;
    const jumpNonce = (location.state as { nonce?: number } | null)?.nonce;
    useEffect(() => {
        if (!jump?.threadId) return;
        setSelected(jump.threadId);
        setHighlightSlot(jump.slot || null);
    }, [jump?.threadId, jump?.slot, jumpNonce]);

    // A draft proposed by this machine's Alma (`alma team submit --draft`)
    // lands here: channel selected, text and reply-to prefilled, cursor in the
    // composer. Nothing is posted until the person presses Enter.
    const [proposed, setProposed] = useState<TeamDraft | null>(null);
    const pendingReplySlot = useRef<string | null>(null);
    const takeDraft = useCallback((d: TeamDraft | null) => {
        if (!d) return;
        setProposed(d);
        setSelected(d.threadId);
        setDraft(d.text);
        setReplyTo(null);
        pendingReplySlot.current = d.replyToSlotId;
        requestAnimationFrame(() => textareaRef.current?.focus());
    }, []);
    useEffect(() => {
        if (!inTeam) return;
        teamApiClient
            .getDraft()
            .then(takeDraft)
            .catch(() => undefined);
    }, [inTeam, takeDraft]);
    useEffect(() => {
        const slot = pendingReplySlot.current;
        if (!slot) return;
        const m = messages.find(x => (x.metadata.slotId ?? x.id) === slot);
        if (m) {
            setReplyTo(m);
            pendingReplySlot.current = null;
        }
        // `proposed` is in the deps so a draft for the channel already on
        // screen (messages unchanged) still resolves its reply target.
    }, [messages, proposed]);
    const discardProposed = () => {
        setProposed(null);
        setDraft('');
        setReplyTo(null);
        pendingReplySlot.current = null;
        void teamApiClient.clearDraft().catch(() => undefined);
    };

    // Live events from this instance's /ws/team (host: forwarded thread sync;
    // member: relayed from the host). Merge by id — another member's
    // submission is a server fact, never an optimistic write.
    const channelIdRef = useRef(channelId);
    channelIdRef.current = channelId;
    useEffect(() => {
        let ws: WebSocket | null = null;
        let closed = false;
        let retry: ReturnType<typeof setTimeout> | null = null;
        const connect = async () => {
            const url = await teamApiClient.getWebSocketURL();
            if (!url || closed) return;
            ws = new WebSocket(url);
            // Anything that happened while this socket was down is only in
            // the host's history now.
            ws.onopen = () => {
                if (channelIdRef.current) void sync(channelIdRef.current);
            };
            ws.onmessage = ev => {
                let payload: { type: string; data: Record<string, unknown> | undefined };
                try {
                    payload = JSON.parse(ev.data);
                } catch {
                    return;
                }
                if (!VISIBLE_EVENTS.has(payload.type)) return;
                const d = (payload.data ?? {}) as Record<string, any>; // eslint-disable-line @typescript-eslint/no-explicit-any
                if (payload.type === 'team_status') {
                    void mutateStatus();
                    // Channels come from the host; a list fetched while it was
                    // unreachable is empty, so refetch once we are back on.
                    if (d?.state === 'connected') {
                        void mutateChannels();
                        if (channelIdRef.current) void sync(channelIdRef.current);
                    }
                    return;
                }
                if (payload.type === 'team_channels_changed') {
                    void mutateChannels(d?.channels, { revalidate: false });
                    return;
                }
                if (payload.type === 'team_members_changed') {
                    void mutateMembers(d as TeamMembers, { revalidate: false });
                    return;
                }
                if (payload.type === 'team_draft') {
                    takeDraft(d as TeamDraft);
                    return;
                }
                if (payload.type === 'team_policy') {
                    void mutatePolicy(d as TeamPolicy, { revalidate: false });
                    // The "silent"/"limit reached" note describes the old policy.
                    setQuiet(null);
                    return;
                }
                const threadId = d?.threadId ?? d?.id;
                if (threadId !== channelIdRef.current) return;
                if (payload.type === 'thread_generating') {
                    setGenerating(d.isGenerating === true);
                    return;
                }
                // The turn is over; its failure notice arrives as a message.
                if (payload.type === 'generation_error') {
                    setGenerating(false);
                    return;
                }
                if (payload.type === 'message_deleted') {
                    setMessages(prev => prev.filter(m => m.id !== d.id && m.id !== d.messageId));
                    return;
                }
                const msg = d as TeamMessage;
                if (!msg?.id || !msg.role) return;
                setMessages(prev => {
                    const idx = prev.findIndex(m => m.id === msg.id);
                    if (idx === -1) return [...prev, msg];
                    const next = prev.slice();
                    next[idx] = msg;
                    return next;
                });
            };
            ws.onclose = () => {
                if (closed) return;
                retry = setTimeout(connect, 3000);
            };
        };
        void connect();
        return () => {
            closed = true;
            if (retry) clearTimeout(retry);
            ws?.close();
        };
    }, [mutateStatus, mutateChannels, mutateMembers, mutatePolicy, takeDraft, sync]);

    const send = async () => {
        const text = draft.trim();
        const files = attachments.flatMap(a => (a.uploaded ? [a.uploaded] : []));
        if (attachments.some(a => !a.uploaded && !a.error)) return; // still uploading
        if ((!text && files.length === 0) || !channelId || sending) return;
        setSending(true);
        setSendError(null);
        try {
            const r = await teamApiClient.submit(channelId, {
                text,
                files,
                replyToSlotId: replyTo ? (replyTo.metadata.slotId ?? replyTo.id) : null,
                quote: replyTo ? replyQuote : null,
                askTeamAlma: ask && !almaSilenced,
            });
            setQuiet(
                r.reason === 'rate_member'
                    ? 'Alma stayed quiet — you have used this hour’s answers.'
                    : r.reason === 'rate_channel'
                      ? 'Alma stayed quiet — this channel has used this hour’s answers.'
                      : r.reason === 'silent'
                        ? 'Alma stayed quiet — the organizer set it to silent.'
                        : null
            );
            setDraft('');
            setReplyTo(null);
            clearAttachments();
            if (proposed) {
                setProposed(null);
                void teamApiClient.clearDraft().catch(() => undefined);
            }
            // The host has the row; make sure this screen does too, whether or
            // not the live event makes it back. An @alma post is persisted by
            // the answer's own turn a moment later, hence the second look.
            void sync(channelId);
            setTimeout(() => void sync(channelId), 2000);
        } catch (err) {
            setSendError(err instanceof Error ? err.message : String(err));
        } finally {
            setSending(false);
            textareaRef.current?.focus();
        }
    };

    if (!status) return null;
    if (!inTeam) {
        return (
            <TeamLanding
                defaultName={status.host.name || ''}
                defaultEmail={status.host.email || ''}
                defaultLink={joinLink}
                onDone={() => void mutateStatus()}
            />
        );
    }

    const myId = status.me?.id ?? null;
    const memberCount = status.mode === 'host' ? status.host.members : null;
    const teamName = status.mode === 'host' ? status.host.name || 'Team' : status.client.teamName || 'Team';
    const empty =
        status.mode === 'host' && memberCount === 0 ? (
            <div className="max-w-xs text-center text-sm text-muted-foreground">
                <div className="text-foreground">#{channel?.name ?? 'general'} is ready.</div>
                <div className="mt-1">Nobody has joined yet — copy an invite link from the members panel.</div>
            </div>
        ) : (
            <div className="max-w-xs text-center text-sm text-muted-foreground">
                <div className="text-foreground">This is the start of #{channel?.name ?? 'general'}.</div>
                <div className="mt-1">{almaSilenced ? 'Everyone in the team sees what is posted here.' : 'Say @alma to bring the team’s Alma in.'}</div>
            </div>
        );

    return (
        <div className="flex h-full min-h-0">
            <TeamChannelRail
                teamName={teamName}
                channels={channels ?? []}
                selected={channelId}
                canCreate={isOrganizer}
                onSelect={id => {
                    setSelected(id);
                    setSearch(null);
                }}
                onChanged={() => void mutateChannels()}
            />
            <div className={cn('relative flex flex-1 flex-col', privatePane ? 'min-w-[360px]' : 'min-w-0')} {...paneDropZoneProps}>
                {/* A sidebar thread dragged over the channel: its right half lights
                    up as where the private pane opens, matching the chat split cue. */}
                {paneDropActive && (
                    <div
                        aria-hidden
                        className={cn(
                            'pointer-events-none absolute z-30 rounded-md border border-primary transition-[left,background-color] duration-150',
                            paneDropZone ? 'bottom-0 left-1/2 right-0 top-0 bg-primary/8' : 'inset-0 bg-transparent'
                        )}
                    />
                )}
                <TeamHeader
                    status={status}
                    channel={channel}
                    members={members}
                    membersOpen={membersOpen}
                    onToggleMembers={toggleMembers}
                    search={search}
                    onSearch={setSearch}
                    onArchive={isOrganizer ? archived => void setArchived(archived) : undefined}
                />
                {search ? (
                    <TeamSearchResults
                        query={search}
                        myId={myId}
                        avatars={avatars}
                        onOpen={hit => {
                            setSelected(hit.threadId);
                            setHighlightSlot(hit.metadata.slotId ?? hit.id);
                            setSearch(null);
                        }}
                    />
                ) : (
                    <TeamMessages
                        channelId={channelId}
                        messages={messages}
                        generating={generating}
                        myId={myId}
                        loading={loading}
                        error={loadError}
                        empty={empty}
                        highlightSlot={highlightSlot}
                        onHighlighted={() => setHighlightSlot(null)}
                        avatars={avatars}
                        onReply={(m, quote) => {
                            setReplyTo(m);
                            setReplyQuote(quote ?? null);
                            textareaRef.current?.focus();
                        }}
                    />
                )}
                {channel?.archivedAt ? (
                    <div
                        data-testid="team-archived-note"
                        className="flex h-12 shrink-0 items-center gap-3 border-t border-border/60 px-5 text-sm text-muted-foreground"
                    >
                        <span className="flex-1 truncate">This channel is archived — nobody can post here.</span>
                        {isOrganizer && (
                            <button
                                type="button"
                                onClick={() => void setArchived(false)}
                                className="shrink-0 rounded-md px-2 py-1 text-xs transition-colors hover:bg-muted/50 hover:text-foreground"
                            >
                                Reopen
                            </button>
                        )}
                    </div>
                ) : (
                    <TeamComposer
                        channelName={channel ? (channel.kind === 'thread' ? channel.name : `#${channel.name}`) : null}
                        value={draft}
                        onChange={next => {
                            setDraft(next);
                            if (quiet) setQuiet(null);
                            if (sendError) setSendError(null);
                        }}
                        onSend={() => void send()}
                        sending={sending}
                        disabled={!channelId}
                        replyTo={replyTo}
                        replyQuote={replyQuote}
                        onCancelReply={() => setReplyTo(null)}
                        proposed={proposed !== null}
                        onDiscardProposed={discardProposed}
                        ask={almaSilenced ? null : ask}
                        onToggleAsk={() => (replyingToPerson ? setReplyAsk(!ask) : setAskTeamAlma(!ask))}
                        mentionables={mentionables}
                        note={sendError ? { text: sendError, tone: 'error' } : quiet ? { text: quiet, tone: 'muted' } : null}
                        textareaRef={textareaRef}
                        attachments={attachments}
                        onAddFiles={addFiles}
                        onRemoveAttachment={removeAttachment}
                    />
                )}
            </div>
            {privatePane && (
                <TeamPrivatePane
                    key={privatePane.threadId}
                    threadId={privatePane.threadId}
                    width={privatePane.width}
                    onResize={resizePrivatePane}
                    onClose={closePrivatePane}
                    canShare={isOrganizer}
                    onShared={sharedId => {
                        closePrivatePane();
                        void mutateChannels();
                        setSelected(sharedId);
                        setSearch(null);
                        toast.success('Shared with the team');
                    }}
                />
            )}
            {membersOpen && <TeamMembersPanel status={status} members={members} onClose={toggleMembers} />}
        </div>
    );
}
