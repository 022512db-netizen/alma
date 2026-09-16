import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { cn } from '@/lib/utils';
import twemoji from 'twemoji';
import type { UIMessage } from 'ai';
import { type ComponentProps, type HTMLAttributes, type Ref, type RefObject, useEffect, useRef } from 'react';

export type MessageProps = HTMLAttributes<HTMLDivElement> & {
    from: UIMessage['role'];
};

export const Message = ({ className, from, ...props }: MessageProps) => (
    <div
        className={cn(
            'group flex w-full items-end justify-end gap-2 min-w-0',
            from === 'user' ? 'is-user [&>div]:max-w-[80%]' : 'is-assistant flex-row-reverse justify-end [&>div]:w-full',
            '[&>div]:min-w-0',
            className
        )}
        {...props}
    />
);

export type MessageContentProps = HTMLAttributes<HTMLDivElement> & {
    isStreaming?: boolean;
    /** The bubble element itself (the box whose height the thread lays out). */
    bodyRef?: Ref<HTMLDivElement>;
    /** The inner wrapper that is exactly as tall as the children (the bubble may be held taller). */
    contentRef?: RefObject<HTMLDivElement>;
};

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

// Cheap pre-check before handing a subtree to twemoji. `twemoji.parse` walks
// EVERY text node of the container and regex-tests each one; on a long,
// tool-heavy message that is a multi-millisecond DOM walk — and it ran for
// every card the virtual list mounted while scrolling, plus on every DOM
// mutation inside a completed card. Almost no message contains an emoji, so a
// single `textContent` scan lets us skip the walk (and skip re-parsing after
// twemoji's own <img> replacements, whose alt text is not in textContent).
const EMOJI_RE = /\p{Extended_Pictographic}|[\u{1F1E6}-\u{1F1FF}]/u;
const hasEmoji = (text: string | null | undefined): boolean => !!text && EMOJI_RE.test(text);
const mutationsHaveEmoji = (records: MutationRecord[]): boolean => {
    for (const record of records) {
        if (record.type === 'characterData') {
            if (hasEmoji(record.target.textContent)) return true;
            continue;
        }
        for (const node of record.addedNodes) {
            if (hasEmoji(node.textContent)) return true;
        }
    }
    return false;
};

const useTwemojiRenderer = (containerRef: RefObject<HTMLElement>, isStreaming: boolean) => {
    useEffect(() => {
        if (typeof window === 'undefined') return;
        const target = containerRef.current;
        if (!target) return;

        // During streaming, skip twemoji parsing entirely to avoid DOM conflicts
        // We'll parse once streaming is complete
        if (isStreaming) {
            return;
        }

        const parseEmojis = () => {
            if (!containerRef.current) return;
            if (!hasEmoji(containerRef.current.textContent)) return;
            twemoji.parse(containerRef.current, TWEMOJI_OPTIONS);
        };

        // Parse emojis once when streaming ends or on initial mount
        parseEmojis();

        // Only observe for mutations when NOT streaming
        // This prevents DOM conflicts during React reconciliation
        if (typeof MutationObserver === 'undefined') {
            return;
        }

        let rafId: number | null = null;
        const scheduleParse = () => {
            if (rafId !== null) {
                cancelAnimationFrame(rafId);
            }
            rafId = window.requestAnimationFrame(() => {
                rafId = null;
                parseEmojis();
            });
        };

        const observer = new MutationObserver(records => {
            if (mutationsHaveEmoji(records)) scheduleParse();
        });
        observer.observe(target, { childList: true, subtree: true, characterData: true });

        return () => {
            observer.disconnect();
            if (rafId !== null) {
                cancelAnimationFrame(rafId);
            }
        };
    }, [containerRef, isStreaming]);
};

export const MessageContent = ({ children, className, isStreaming = false, bodyRef, contentRef: externalContentRef, ...props }: MessageContentProps) => {
    const ownContentRef = useRef<HTMLDivElement>(null);
    const contentRef = externalContentRef ?? ownContentRef;
    useTwemojiRenderer(contentRef, isStreaming);

    return (
        <div
            ref={bodyRef}
            className={cn(
                // `overflow-clip`, not `overflow-hidden`: both clip the same way,
                // but `hidden` makes this a scroll container, which becomes the
                // scrollport for any `position: sticky` descendant. Since this box
                // never scrolls, a sticky subagent-card header would silently do
                // nothing. `clip` clips without creating that scrollport, so sticky
                // resolves against the real chat scroller.
                'flex flex-col gap-2 overflow-clip rounded-lg px-4 py-3 text-foreground text-ui-base min-w-0',
                'group-[.is-user]:rounded-[24px_4px_24px_24px] group-[.is-user]:bg-[var(--chat-user-bg)] group-[.is-user]:text-[var(--chat-user-foreground)]',
                'group-[.is-assistant]:bg-secondary group-[.is-assistant]:text-foreground group-[.is-assistant]:py-0',
                className
            )}
            {...props}
        >
            <div ref={contentRef} className="is-user:dark min-w-0">
                {children}
            </div>
        </div>
    );
};

export type MessageAvatarProps = ComponentProps<typeof Avatar> & {
    src: string;
    name?: string;
};

export const MessageAvatar = ({ src, name, className, ...props }: MessageAvatarProps) => (
    <Avatar className={cn('size-8 ring ring-1 ring-border', className)} {...props}>
        <AvatarImage alt="" className="mt-0 mb-0" src={src} />
        <AvatarFallback>{name?.slice(0, 2) || 'ME'}</AvatarFallback>
    </Avatar>
);
