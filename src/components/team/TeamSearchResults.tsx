import { useMemo } from 'react';
import useSWR from 'swr';
import { LoadingOrb } from '@/components/ui/loading-orb';
import { teamApiClient, type TeamMessage } from '@/services/teamApiClient';
import { AlmaAvatar, PersonAvatar } from './TeamAvatar';
import { authorOf, imagesOf, textOf } from './teamText';

/**
 * 搜索结果 — every channel, newest first. A hit is one row: who, where,
 * when, and the part of the post that matched. Clicking it opens the
 * channel at that message.
 */

type Hit = TeamMessage & { channelName: string; channelKind?: 'channel' | 'thread' };

function whenOf(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const now = new Date();
    const sameYear = d.getFullYear() === now.getFullYear();
    const day =
        d.toDateString() === now.toDateString()
            ? 'Today'
            : d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', ...(sameYear ? {} : { year: 'numeric' }) });
    return `${day} · ${d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}`;
}

/** The sentence around the first match, with the match itself set in the foreground colour. */
function Snippet({ text, query }: { text: string; query: string }) {
    const q = query.trim().toLowerCase();
    const at = q ? text.toLowerCase().indexOf(q) : -1;
    if (at === -1) return <>{text.slice(0, 200)}</>;
    const start = Math.max(0, at - 70);
    const end = Math.min(text.length, at + q.length + 130);
    return (
        <>
            {start > 0 && '…'}
            {text.slice(start, at)}
            <span className="text-foreground">{text.slice(at, at + q.length)}</span>
            {text.slice(at + q.length, end)}
            {end < text.length && '…'}
        </>
    );
}

export function TeamSearchResults({
    query,
    myId,
    avatars,
    onOpen,
}: {
    query: string;
    myId: string | null;
    /** Current avatar per member, so old hits follow a member's profile. */
    avatars?: Record<string, string | null>;
    onOpen: (hit: Hit) => void;
}) {
    const { data, error, isLoading } = useSWR<Hit[]>(['team-search', query], () => teamApiClient.search(query), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
        keepPreviousData: true,
    });
    const hits = useMemo(() => data ?? [], [data]);

    return (
        <div className="min-h-0 flex-1 overflow-y-auto">
            <div className="mx-auto max-w-3xl px-6 py-4">
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    {isLoading && !data ? (
                        <>
                            <LoadingOrb kind="thinking" label="Searching" cssSize={14} />
                            <span>Searching…</span>
                        </>
                    ) : error ? (
                        <span className="text-destructive">{error instanceof Error ? error.message : String(error)}</span>
                    ) : (
                        <span>
                            {hits.length === 0 ? 'Nothing' : hits.length === 1 ? '1 message' : `${hits.length} messages`} for{' '}
                            <span className="text-foreground">“{query}”</span>
                            {hits.length >= 50 && ' — the 50 newest'}
                        </span>
                    )}
                </div>
                <div className="mt-2 flex flex-col">
                    {hits.map(h => {
                        const isAlma = h.role === 'assistant';
                        const mine = !isAlma && h.metadata.teamAuthor?.memberId === myId;
                        const text = textOf(h);
                        const images = imagesOf(h);
                        return (
                            <button
                                key={h.id}
                                type="button"
                                onClick={() => onOpen(h)}
                                className="flex gap-3 rounded-lg px-3 py-2.5 text-left transition-colors hover:bg-muted/60"
                            >
                                <div className="mt-0.5 shrink-0">
                                    {isAlma ? (
                                        <AlmaAvatar size={24} />
                                    ) : (
                                        <PersonAvatar
                                            name={authorOf(h)}
                                            avatar={
                                                (h.metadata.teamAuthor?.memberId && avatars?.[h.metadata.teamAuthor.memberId]) ??
                                                h.metadata.teamAuthor?.avatar ??
                                                null
                                            }
                                            size={24}
                                        />
                                    )}
                                </div>
                                <div className="min-w-0 flex-1 text-left">
                                    <div className="flex items-baseline gap-2 text-xs">
                                        <span className="font-medium text-foreground">{mine ? 'You' : authorOf(h)}</span>
                                        <span className="text-muted-foreground">{h.channelKind === 'thread' ? h.channelName : `#${h.channelName}`}</span>
                                        <span className="text-muted-foreground">{whenOf(h.timestamp)}</span>
                                    </div>
                                    <div className="mt-0.5 line-clamp-3 text-sm leading-6 text-muted-foreground">
                                        {text ? (
                                            <Snippet text={text} query={query} />
                                        ) : images.length > 0 ? (
                                            `${images.length === 1 ? 'An image' : `${images.length} images`}`
                                        ) : (
                                            ''
                                        )}
                                    </div>
                                </div>
                            </button>
                        );
                    })}
                </div>
            </div>
        </div>
    );
}
