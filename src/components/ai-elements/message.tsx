import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { cn } from '@/lib/utils';
import twemoji from 'twemoji';
import type { UIMessage } from 'ai';
import { type ComponentProps, type HTMLAttributes, type RefObject, useEffect, useRef } from 'react';

export type MessageProps = HTMLAttributes<HTMLDivElement> & {
    from: UIMessage['role'];
};

export const Message = ({ className, from, ...props }: MessageProps) => (
    <div
        className={cn(
            'group flex w-full items-end justify-end gap-2 py-4 min-w-0',
            from === 'user' ? 'is-user' : 'is-assistant flex-row-reverse justify-end',
            '[&>div]:max-w-[80%] [&>div]:min-w-0',
            className
        )}
        {...props}
    />
);

export type MessageContentProps = HTMLAttributes<HTMLDivElement>;

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

const useTwemojiRenderer = (containerRef: RefObject<HTMLElement>) => {
    useEffect(() => {
        if (typeof window === 'undefined') return;
        const target = containerRef.current;
        if (!target) return;

        const parseEmojis = () => {
            if (!containerRef.current) return;
            twemoji.parse(containerRef.current, TWEMOJI_OPTIONS);
        };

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

        scheduleParse();

        if (typeof MutationObserver === 'undefined') {
            return () => {
                if (rafId !== null) {
                    cancelAnimationFrame(rafId);
                }
            };
        }

        const observer = new MutationObserver(scheduleParse);
        observer.observe(target, { childList: true, subtree: true, characterData: true });

        return () => {
            observer.disconnect();
            if (rafId !== null) {
                cancelAnimationFrame(rafId);
            }
        };
    }, [containerRef]);
};

export const MessageContent = ({ children, className, ...props }: MessageContentProps) => {
    const contentRef = useRef<HTMLDivElement>(null);
    useTwemojiRenderer(contentRef);

    return (
        <div
            className={cn(
                'flex flex-col gap-2 overflow-hidden rounded-lg px-4 py-3 text-foreground text-ui-base min-w-0',
                'group-[.is-user]:rounded-[24px_4px_24px_24px] group-[.is-user]:bg-[var(--chat-user-bg)] group-[.is-user]:text-[var(--chat-user-foreground)]',
                'group-[.is-assistant]:bg-secondary group-[.is-assistant]:text-foreground',
                className
            )}
            {...props}
        >
            <div ref={contentRef} className="is-user:dark min-w-0 overflow-hidden">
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
