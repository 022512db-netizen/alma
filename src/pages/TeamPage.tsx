import { useCallback, useEffect, useRef, useState } from 'react';
import useSWR from 'swr';
import { teamApiClient, type TeamChannel, type TeamDraft, type TeamMessage, type TeamPolicy, type TeamStatus } from '@/services/teamApiClient';
import { useSettings } from '@/hooks/useSettings';
import { TeamLanding } from '@/components/team/TeamLanding';
import { TeamHeader } from '@/components/team/TeamHeader';
import { TeamMessages } from '@/components/team/TeamMessages';
import { TeamComposer } from '@/components/team/TeamComposer';

/**
 * 团队频道 (team channel) — the left column of the concept in
 * docs/team-workspace-design.md, shipped first as its own page.
 *
 * Everything here is visible to every member; the user's private chats are
 * never on this page. Submissions are plain text (+ reply-to), and the
 * team's Alma answers only when addressed — @alma, the ask toggle, or one of
 * the organizer's topics.
 */

const VISIBLE_EVENTS = new Set([
    'message_added',
    'message_updated',
    'message_deleted',
    'thread_generating',
    'team_channels_changed',
    'team_status',
    'team_draft',
    'team_policy',
]);

export function TeamPage() {
    const { data: status, mutate: mutateStatus } = useSWR<TeamStatus>('team-status', () => teamApiClient.getStatus(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const inTeam = status?.mode === 'host' || status?.mode === 'member';
    const { data: channels, mutate: mutateChannels } = useSWR<TeamChannel[]>(inTeam ? 'team-channels' : null, () => teamApiClient.getChannels(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const [selected, setSelected] = useState<string | null>(null);
    const channelId = selected ?? channels?.[0]?.threadId ?? null;
    const channel = channels?.find(c => c.threadId === channelId) ?? null;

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
    const [sending, setSending] = useState(false);
    const [sendError, setSendError] = useState<string | null>(null);
    const textareaRef = useRef<HTMLTextAreaElement>(null);

    // "Ask the team's Alma" is explicit. A member with no model of their own
    // has nothing else to ask, so for them it starts on (design doc: 成员"用团队模型").
    const { settings } = useSettings();
    const hasOwnModel = Boolean(settings?.chat?.defaultModel);
    const [askTeamAlma, setAskTeamAlma] = useState<boolean | null>(null);
    const ask = askTeamAlma ?? (settings ? !hasOwnModel : false);

    // The organizer's policy: mode decides whether asking is even possible for
    // a member; topics become @ candidates. Updated live over /ws/team.
    const { data: policy, mutate: mutatePolicy } = useSWR<TeamPolicy>(inTeam ? 'team-policy' : null, () => teamApiClient.getPolicy(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
    const isOrganizer = status?.mode === 'host';
    const almaSilenced = !isOrganizer && policy?.mode === 'silent';
    // Why the last post got no answer although it asked for one (rate limit, silence).
    const [quiet, setQuiet] = useState<string | null>(null);
    const mentionables = [...(almaSilenced ? [] : ['alma']), ...(policy?.topics ?? [])];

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
                    if (d?.state === 'connected') void mutateChannels();
                    return;
                }
                if (payload.type === 'team_channels_changed') {
                    void mutateChannels(d?.channels, { revalidate: false });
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
    }, [mutateStatus, mutateChannels, mutatePolicy, takeDraft]);

    const send = async () => {
        const text = draft.trim();
        if (!text || !channelId || sending) return;
        setSending(true);
        setSendError(null);
        try {
            const r = await teamApiClient.submit(channelId, {
                text,
                replyToSlotId: replyTo ? (replyTo.metadata.slotId ?? replyTo.id) : null,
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
            if (proposed) {
                setProposed(null);
                void teamApiClient.clearDraft().catch(() => undefined);
            }
        } catch (err) {
            setSendError(err instanceof Error ? err.message : String(err));
        } finally {
            setSending(false);
            textareaRef.current?.focus();
        }
    };

    if (!status) return null;
    if (!inTeam) {
        return <TeamLanding defaultName={status.host.name || ''} onDone={() => void mutateStatus()} />;
    }

    const myId = status.me?.id ?? null;
    const memberCount = status.mode === 'host' ? status.host.members : null;
    const empty =
        status.mode === 'host' && memberCount === 0 ? (
            <div className="max-w-xs text-center text-sm text-muted-foreground">
                <div className="text-foreground">#{channel?.name ?? 'general'} is ready.</div>
                <div className="mt-1">Nobody has joined yet — copy an invite link from the online list above.</div>
            </div>
        ) : (
            <div className="max-w-xs text-center text-sm text-muted-foreground">
                <div className="text-foreground">This is the start of #{channel?.name ?? 'general'}.</div>
                <div className="mt-1">{almaSilenced ? 'Everyone in the team sees what is posted here.' : 'Say @alma to bring the team’s Alma in.'}</div>
            </div>
        );

    return (
        <div className="flex h-full min-h-0 flex-col">
            <TeamHeader
                status={status}
                channels={channels ?? []}
                channel={channel}
                onSelectChannel={setSelected}
                onChannelsChanged={() => void mutateChannels()}
            />
            <TeamMessages
                messages={messages}
                generating={generating}
                myId={myId}
                loading={loading}
                error={loadError}
                empty={empty}
                onReply={m => {
                    setReplyTo(m);
                    textareaRef.current?.focus();
                }}
            />
            <TeamComposer
                channelName={channel?.name ?? null}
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
                onCancelReply={() => setReplyTo(null)}
                proposed={proposed !== null}
                onDiscardProposed={discardProposed}
                ask={almaSilenced ? null : ask}
                onToggleAsk={() => setAskTeamAlma(!ask)}
                mentionables={mentionables}
                note={sendError ? { text: sendError, tone: 'error' } : quiet ? { text: quiet, tone: 'muted' } : null}
                textareaRef={textareaRef}
            />
        </div>
    );
}
