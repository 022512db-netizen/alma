'use client';

import { ScrollArea, ScrollBar } from '@/components/ui/scroll-area';
import { cn } from '@/lib/utils';
import type { ComponentProps, ButtonHTMLAttributes } from 'react';
import ReactMarkdown from 'react-markdown';

export type SuggestionsProps = ComponentProps<typeof ScrollArea>;

export const Suggestions = ({ className, children, ...props }: SuggestionsProps) => (
    <ScrollArea className="w-full overflow-x-auto whitespace-nowrap" {...props}>
        <div className={cn('flex w-max flex-nowrap items-center gap-2', className)}>{children}</div>
        <ScrollBar className="hidden" orientation="horizontal" />
    </ScrollArea>
);

export type SuggestionProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick'> & {
    suggestion: string;
    onClick?: (suggestion: string) => void;
};

export const Suggestion = ({ suggestion, onClick, className, children, disabled, ...props }: SuggestionProps) => {
    const handleClick = () => {
        if (!disabled) {
            onClick?.(suggestion);
        }
    };

    return (
        <button
            type="button"
            onClick={handleClick}
            disabled={disabled}
            className={cn(
                // Base styles
                'inline-flex items-center justify-center whitespace-nowrap',
                'rounded-full px-4 py-1.5 text-sm font-medium',
                // Colors - subtle glass effect
                'bg-muted/50 text-foreground/80',
                'border border-border/40',
                // Hover & focus states
                'transition-all duration-200 ease-out',
                'hover:bg-muted hover:text-foreground hover:border-border/60',
                'hover:shadow-sm',
                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50',
                // Active state
                'active:scale-[0.98]',
                // Disabled state
                'disabled:pointer-events-none disabled:opacity-50',
                // Custom class
                className
            )}
            {...props}
        >
            {children || (
                <ReactMarkdown
                    components={{
                        p: ({ children }) => <span>{children}</span>,
                        strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
                        em: ({ children }) => <em>{children}</em>,
                        code: ({ children }) => <code className="rounded bg-muted px-1 font-mono text-xs">{children}</code>,
                    }}
                    allowedElements={['p', 'strong', 'em', 'code']}
                    unwrapDisallowed
                >
                    {suggestion}
                </ReactMarkdown>
            )}
        </button>
    );
};
