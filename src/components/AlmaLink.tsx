import { useCallback, type ReactNode } from 'react';
import { useThreadJump } from '@/lib/threadJump';
import { useSetAtom } from 'jotai';
import useSWR from 'swr';
import { ArrowUpRight, MessageCircle, MessageSquarePlus, PencilLine, Settings } from 'lucide-react';
import { cn } from '@/lib/utils';
import { parseAlmaUri, type AlmaUri } from '@/lib/almaUri';
import { parseReferenceUri } from '@/lib/references/core';
import { ReferenceChip } from '@/components/references/ReferenceChip';
import { composerPrefillAtom, makeComposerPrefill } from '@/atoms/composerPrefill';
import { chatApiClient } from '@/services/chatApiClient';
import type { ChatThread } from '@/types/chat';

interface AlmaLinkProps {
    href: string;
    className?: string;
    children?: ReactNode;
}

interface CardData {
    icon: ReactNode;
    title: string;
    subtitle?: string;
    onClick: () => void;
}

// Multiple alma://thread/<id> links on the same page share one fetch — SWR
// dedupes by the stable string key.
function useAllThreads() {
    const { data } = useSWR<ChatThread[]>('alma-link:thread-list', () => chatApiClient.getAllThreads(), { revalidateOnFocus: false });
    return data;
}

function resolveCard(args: {
    uri: AlmaUri;
    childText: string;
    threads: ChatThread[] | undefined;
    navigate: ReturnType<typeof useThreadJump>;
    setPrefill: (p: ReturnType<typeof makeComposerPrefill>) => void;
}): CardData {
    const { uri, childText, threads, navigate, setPrefill } = args;

    switch (uri.kind) {
        case 'thread': {
            const thread = threads?.find(t => t.id === uri.id);
            const fallback = `Thread ${uri.id.slice(0, 8)}`;
            const title = childText && childText !== `alma://thread/${uri.id}` ? childText : thread?.title || fallback;
            const subtitle = thread?.title && childText && childText !== thread.title ? thread.title : undefined;
            return {
                icon: <MessageCircle size={14} strokeWidth={1.8} />,
                title,
                subtitle,
                onClick: () => {
                    const target = uri.messageId ? `/chat/${uri.id}#msg-${uri.messageId}` : `/chat/${uri.id}`;
                    navigate(target);
                },
            };
        }
        case 'thread-new':
            return {
                icon: <MessageSquarePlus size={14} strokeWidth={1.8} />,
                title: childText || 'New chat',
                onClick: () => navigate('/'),
            };
        case 'compose': {
            const preview = uri.text ? uri.text.slice(0, 60) + (uri.text.length > 60 ? '…' : '') : undefined;
            const title = childText || (uri.text ? 'Draft message' : 'Compose');
            const subtitle = childText && preview && childText !== preview ? preview : !childText ? preview : undefined;
            return {
                icon: <PencilLine size={14} strokeWidth={1.8} />,
                title,
                subtitle,
                onClick: () => {
                    if (uri.text) setPrefill(makeComposerPrefill(uri.text));
                    if (uri.thread === 'new') {
                        // New-chat hero lives at '/', not '/chat' (which is a
                        // void empty state with no composer).
                        navigate('/');
                    } else if (uri.thread) {
                        navigate(`/chat/${uri.thread}`);
                    }
                    // No thread param = stay on the current page; the active
                    // Chat or Main consumes the prefill atom and drops it in.
                },
            };
        }
        case 'settings': {
            const sectionLabel = uri.section ?? 'general';
            const title = childText || `Settings · ${sectionLabel}`;
            return {
                icon: <Settings size={14} strokeWidth={1.8} />,
                title,
                onClick: () => {
                    const target = uri.section ? (uri.anchor ? `${uri.section}#${uri.anchor}` : uri.section) : 'general';
                    window.settingsWindow?.open(target).catch(err => {
                        console.warn('Failed to open settings window:', err);
                    });
                },
            };
        }
    }
}

export function AlmaLink({ href, className, children }: AlmaLinkProps) {
    // Thread cards are in-conversation jumps: they leave a breadcrumb back.
    const navigate = useThreadJump();
    const setPrefill = useSetAtom(composerPrefillAtom);
    // Always called so hook order stays stable; SWR makes this cheap when the
    // current link isn't a thread link.
    const threads = useAllThreads();

    const childText = typeof children === 'string' ? children : '';
    const parsed = parseAlmaUri(href);

    const card = parsed.ok ? resolveCard({ uri: parsed.value, childText, threads, navigate, setPrefill }) : null;

    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            e.preventDefault();
            card?.onClick();
        },
        [card]
    );

    // Reference URIs (alma://<kind>/<id> for any referenceable object, including
    // threads and slot-addressed messages) render as reference chips with a
    // hover card (summary + backlinks). Only the legacy navigation namespaces
    // (compose, settings, thread/new) fall through to the deep-link cards.
    // Placed after every hook so hook order stays stable.
    const reference = parseReferenceUri(href);
    if (reference) {
        const label = childText && childText !== href ? childText : undefined;
        return <ReferenceChip uri={reference.uri} label={label} variant="card" className={className} />;
    }

    if (!card) {
        return (
            <span
                className={cn(
                    'inline-flex items-center gap-1 rounded-md bg-muted/50 px-1.5 py-0.5 text-xs text-muted-foreground/70 line-through decoration-muted-foreground/40',
                    className
                )}
                title={parsed.ok ? undefined : parsed.reason}
            >
                {children || href}
            </span>
        );
    }

    return (
        <a
            href={href}
            onClick={handleClick}
            data-alma-link="true"
            className={cn(
                'inline-flex items-center gap-1.5 rounded-md border border-border/60 bg-muted/40 px-2 py-0.5 text-sm font-medium text-foreground no-underline align-baseline transition-colors hover:bg-muted hover:border-border cursor-pointer',
                className
            )}
        >
            <span className="text-primary shrink-0">{card.icon}</span>
            <span className="truncate max-w-[28ch]">{card.title}</span>
            {card.subtitle ? <span className="text-muted-foreground text-xs truncate max-w-[20ch]">· {card.subtitle}</span> : null}
            <ArrowUpRight size={12} strokeWidth={1.8} className="text-muted-foreground shrink-0" />
        </a>
    );
}
