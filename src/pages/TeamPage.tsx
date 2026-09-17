import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import useSWR from 'swr';
import { Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Response } from '@/components/ai-elements/response';
import { teamApiClient, type TeamChannel, type TeamDraft, type TeamMessage, type TeamPolicy, type TeamStatus } from '@/services/teamApiClient';
import { useSettings } from '@/hooks/useSettings';
import { cn } from '@/lib/utils';

/**
 * 团队频道 (team channel) — the left column of the concept in
 * docs/team-workspace-design.md, shipped first as its own page.
 *
 * Everything here is visible to every member; the user's private chats are
 * never on this page. Submissions are plain text (+ reply-to) in P0, and the
 * team's Alma answers only when addressed with @alma.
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

/** The `@…` token the caret is in, if any — what the candidate row completes. */
function mentionAtCaret(text: string, caret: number): { start: number; query: string } | null {
    const before = text.slice(0, caret);
    const m = /(^|\s)@([^\s@]*)$/.exec(before);
    if (!m) return null;
    return { start: before.length - m[2].length - 1, query: m[2] };
}

function textOf(m: TeamMessage): string {
    return (m.parts || [])
        .filter((p): p is { type: 'text'; text: string } => p?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}

function toolCount(m: TeamMessage): number {
    return (m.parts || []).filter(p => typeof p?.type === 'string' && (p.type.startsWith('tool-') || p.type === 'dynamic-tool')).length;
}

function timeLabel(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const today = new Date();
    const sameDay = d.toDateString() === today.toDateString();
    return sameDay
        ? d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
        : d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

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
    const [caret, setCaret] = useState(0);
    const mention = useMemo(() => mentionAtCaret(draft, caret), [draft, caret]);
    const candidates = useMemo(() => {
        if (!mention) return [];
        const q = mention.query.toLowerCase();
        const all = [...(almaSilenced ? [] : ['alma']), ...(policy?.topics ?? [])];
        return all.filter(c => c.toLowerCase().includes(q)).slice(0, 8);
    }, [mention, policy, almaSilenced]);
    const complete = (candidate: string) => {
        if (!mention) return;
        // `@alma` / `@keyword` read as an address; an alma:// ref goes in bare (the host matches it verbatim).
        const insert = candidate.startsWith('alma://') ? candidate : `@${candidate}`;
        const next = `${draft.slice(0, mention.start)}${insert} ${draft.slice(caret)}`;
        setDraft(next);
        const pos = mention.start + insert.length + 1;
        requestAnimationFrame(() => {
            const el = textareaRef.current;
            if (!el) return;
            el.focus();
            el.setSelectionRange(pos, pos);
            setCaret(pos);
        });
    };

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

    // Stay pinned to the bottom while new rows arrive, unless the reader scrolled up.
    const listRef = useRef<HTMLDivElement>(null);
    const pinnedRef = useRef(true);
    useEffect(() => {
        const el = listRef.current;
        if (!el || !pinnedRef.current) return;
        el.scrollTop = el.scrollHeight;
    }, [messages]);
    const onListScroll = () => {
        const el = listRef.current;
        if (!el) return;
        pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
    };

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
                    ? 'team Alma didn’t answer — your hourly limit is reached'
                    : r.reason === 'rate_channel'
                      ? 'team Alma didn’t answer — this channel’s hourly limit is reached'
                      : r.reason === 'silent'
                        ? 'team Alma is silent for members'
                        : null
            );
            setDraft('');
            setReplyTo(null);
            if (proposed) {
                setProposed(null);
                void teamApiClient.clearDraft().catch(() => undefined);
            }
            pinnedRef.current = true;
        } catch (err) {
            setSendError(err instanceof Error ? err.message : String(err));
        } finally {
            setSending(false);
            textareaRef.current?.focus();
        }
    };

    const bySlot = useMemo(() => {
        const map = new Map<string, TeamMessage>();
        for (const m of messages) map.set(m.metadata.slotId ?? m.id, m);
        return map;
    }, [messages]);

    const myId = status?.me?.id ?? null;
    const teamName = status?.mode === 'host' ? status.host.name : (status?.client.teamName ?? '');
    const connectionNote =
        status?.mode === 'member' && status.client.state !== 'connected'
            ? status.client.state === 'error'
                ? (status.client.lastError ?? 'error')
                : status.client.lastError
                  ? 'reconnecting…'
                  : `${status.client.state}…`
            : null;

    if (status && !inTeam) {
        return (
            <div className="flex h-full flex-col items-start justify-center gap-3 p-8">
                <div className="text-sm">Not in a team.</div>
                <div className="max-w-md text-xs text-muted-foreground">
                    Host a team from this Alma, or join someone else's with an invite code. Your private chats stay on your machine either way.
                </div>
                <Button variant="ghost" size="sm" className="px-2" onClick={() => window.settingsWindow?.open('team').catch(console.error)}>
                    Open team settings
                </Button>
            </div>
        );
    }

    return (
        <div className="flex h-full min-h-0">
            <aside className="flex w-52 shrink-0 flex-col border-r border-border/60">
                <div className="px-4 pb-2 pt-4">
                    <div className="truncate text-sm font-medium">{teamName || 'Team'}</div>
                    <div className="truncate text-xs text-muted-foreground">
                        {status?.mode === 'host'
                            ? `hosting · ${status.host.members} member${status.host.members === 1 ? '' : 's'}`
                            : (connectionNote ?? 'connected')}
                    </div>
                </div>
                <div className="flex-1 overflow-auto py-1">
                    {(channels ?? []).map(c => (
                        <button
                            key={c.threadId}
                            type="button"
                            onClick={() => setSelected(c.threadId)}
                            className={cn(
                                'flex w-full items-center gap-2 px-4 py-1.5 text-left text-sm hover:bg-muted',
                                c.threadId === channelId ? 'text-foreground' : 'text-muted-foreground'
                            )}
                        >
                            <span className="truncate">#{c.name}</span>
                            {c.generating && <Loader2 size={12} className="shrink-0 animate-spin text-muted-foreground" />}
                        </button>
                    ))}
                </div>
            </aside>

            <section className="flex min-w-0 flex-1 flex-col">
                <div className="flex items-baseline gap-2 border-b border-border/60 px-5 py-3">
                    <div className="text-sm font-medium">{channel ? `#${channel.name}` : ''}</div>
                    {generating && <span className="text-xs text-muted-foreground">Alma is answering…</span>}
                </div>

                <div ref={listRef} onScroll={onListScroll} className="flex-1 overflow-auto px-5 py-3">
                    {loading && messages.length === 0 && <div className="text-xs text-muted-foreground">Loading…</div>}
                    {loadError && <div className="text-xs text-destructive">{loadError}</div>}
                    {!loading && !loadError && messages.length === 0 && <div className="text-xs text-muted-foreground">Nothing here yet.</div>}
                    {messages.map(m => {
                        const isAssistant = m.role === 'assistant';
                        const author = isAssistant ? 'Alma' : (m.metadata.teamAuthor?.name ?? 'someone');
                        const mine = !isAssistant && m.metadata.teamAuthor?.memberId === myId;
                        const replied = m.metadata.replyToSlotId ? bySlot.get(m.metadata.replyToSlotId) : undefined;
                        const text = textOf(m);
                        const tools = isAssistant ? toolCount(m) : 0;
                        return (
                            <div key={m.id} className="group py-2">
                                <div className="flex items-baseline gap-2 text-xs text-muted-foreground">
                                    <span className={cn(mine && 'text-foreground')}>{author}</span>
                                    <span>{timeLabel(m.timestamp)}</span>
                                    {!isAssistant && (
                                        <button
                                            type="button"
                                            className="opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100"
                                            onClick={() => {
                                                setReplyTo(m);
                                                textareaRef.current?.focus();
                                            }}
                                        >
                                            reply
                                        </button>
                                    )}
                                </div>
                                {replied && (
                                    <div className="mt-0.5 truncate border-l-2 border-border pl-2 text-xs text-muted-foreground">
                                        {replied.role === 'assistant' ? 'Alma' : (replied.metadata.teamAuthor?.name ?? 'someone')}:{' '}
                                        {textOf(replied).slice(0, 120)}
                                    </div>
                                )}
                                {isAssistant ? (
                                    <div className="mt-1 text-sm">
                                        {tools > 0 && (
                                            <div className="text-xs text-muted-foreground">
                                                used {tools} tool{tools === 1 ? '' : 's'}
                                            </div>
                                        )}
                                        <Response isStreaming={generating && m.id === messages[messages.length - 1]?.id}>{text}</Response>
                                    </div>
                                ) : (
                                    <div className="mt-1 whitespace-pre-wrap break-words text-sm">{text}</div>
                                )}
                            </div>
                        );
                    })}
                </div>

                <div className="border-t border-border/60 px-5 py-3">
                    {proposed && (
                        <div className="mb-1 flex items-baseline gap-2 text-xs text-muted-foreground">
                            <span>drafted by your Alma — post it, edit it, or</span>
                            <button type="button" className="hover:text-foreground" onClick={discardProposed}>
                                discard
                            </button>
                        </div>
                    )}
                    {replyTo && (
                        <div className="mb-1 flex items-baseline gap-2 text-xs text-muted-foreground">
                            <span className="truncate">
                                replying to {replyTo.metadata.teamAuthor?.name ?? 'someone'}: {textOf(replyTo).slice(0, 80)}
                            </span>
                            <button type="button" className="hover:text-foreground" onClick={() => setReplyTo(null)}>
                                cancel
                            </button>
                        </div>
                    )}
                    <textarea
                        ref={textareaRef}
                        value={draft}
                        onChange={e => {
                            setDraft(e.target.value);
                            setCaret(e.target.selectionStart ?? e.target.value.length);
                            if (quiet) setQuiet(null);
                        }}
                        onSelect={e => setCaret((e.target as HTMLTextAreaElement).selectionStart ?? 0)}
                        onKeyDown={e => {
                            if (e.nativeEvent.isComposing) return;
                            if (e.key === 'Tab' && candidates.length > 0) {
                                e.preventDefault();
                                complete(candidates[0]);
                                return;
                            }
                            if (e.key === 'Enter' && !e.shiftKey) {
                                e.preventDefault();
                                void send();
                            }
                        }}
                        placeholder={channel ? (almaSilenced ? `Post to #${channel.name}` : `Post to #${channel.name} — @alma to ask the team's Alma`) : ''}
                        disabled={!channelId || sending}
                        rows={2}
                        className="w-full resize-none bg-transparent text-sm outline-none placeholder:text-muted-foreground/70"
                    />
                    {candidates.length > 0 && (
                        <div className="mb-1 flex flex-wrap items-baseline gap-3 text-xs text-muted-foreground" role="listbox" aria-label="Mention candidates">
                            {candidates.map((c, i) => (
                                <button
                                    key={c}
                                    type="button"
                                    role="option"
                                    aria-selected={i === 0}
                                    className={cn('font-mono transition-colors hover:text-foreground', i === 0 && 'text-foreground')}
                                    onMouseDown={e => e.preventDefault()}
                                    onClick={() => complete(c)}
                                >
                                    {c.startsWith('alma://') ? c : `@${c}`}
                                </button>
                            ))}
                            <span>Tab to complete</span>
                        </div>
                    )}
                    <div className="flex items-baseline gap-3 text-xs text-muted-foreground">
                        <span>Enter to post · Shift+Enter for a new line</span>
                        {almaSilenced ? (
                            <span title="The organizer set the team's Alma to silent">team Alma is silent here</span>
                        ) : (
                            <button
                                type="button"
                                aria-pressed={ask}
                                title={ask ? "The team's Alma will answer this post" : 'Only people will see this post unless it says @alma'}
                                className={cn('transition-colors hover:text-foreground', ask && 'text-foreground')}
                                onClick={() => setAskTeamAlma(!ask)}
                            >
                                {ask ? '✓ ask team Alma' : 'ask team Alma'}
                            </button>
                        )}
                        {sending && <span>posting…</span>}
                        {sendError && <span className="text-destructive">{sendError}</span>}
                        {!sending && !sendError && quiet && <span>{quiet}</span>}
                    </div>
                </div>
            </section>
        </div>
    );
}
