'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useEffect, useRef } from 'react';
import { Streamdown } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';

type ResponseProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
};

// Custom link component that opens URLs in the default browser
// Preserves streamdown's default link styles: "wrap-anywhere font-medium text-primary underline"
const ExternalLink = ({ href, className, children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                e.preventDefault();
                window.systemFile?.openExternal(href).catch(err => {
                    console.error('Failed to open external URL:', err);
                });
            }
        },
        [href]
    );

    const isIncomplete = href === 'streamdown:incomplete-link';

    return (
        <a
            href={href}
            className={cn('wrap-anywhere font-medium text-primary underline', className)}
            data-incomplete={isIncomplete}
            data-streamdown="link"
            rel="noreferrer"
            target="_blank"
            onClick={handleClick}
            {...props}
        >
            {children}
        </a>
    );
};

export const Response = memo(
    ({ className, isStreaming = false, components, ...props }: ResponseProps) => {
        const previousContentRef = useRef(props.children);
        const charCounterRef = useRef(0);
        const { settings } = useSettings();

        // Initialize synth with settings
        useEffect(() => {
            const soundConfig = settings?.chat.soundEffects;
            if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                chatSynthManager.initialize();
                chatSynthManager.setVolume(soundConfig.volume);
                chatSynthManager.setPreset(soundConfig.synthPreset);
            }
        }, [settings?.chat.soundEffects]);

        useEffect(() => {
            const currentContent = typeof props.children === 'string' ? props.children : '';
            const previousContent = typeof previousContentRef.current === 'string' ? previousContentRef.current : '';
            const contentChanged = currentContent !== previousContent;
            const contentIncreased = currentContent.length > previousContent.length;

            if (isStreaming && contentChanged && contentIncreased) {
                const soundConfig = settings?.chat.soundEffects;
                if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                    // Calculate number of new characters
                    const newCharsCount = currentContent.length - previousContent.length;

                    // Play a note every 2 characters (like ryos)
                    for (let i = 0; i < newCharsCount; i++) {
                        charCounterRef.current++;
                        if (charCounterRef.current % 2 === 0) {
                            chatSynthManager.playNote();
                        }
                    }
                }
            }

            // Reset counter when streaming stops
            if (!isStreaming && previousContentRef.current !== props.children) {
                charCounterRef.current = 0;
            }

            previousContentRef.current = props.children;
        }, [isStreaming, props.children, settings?.chat.soundEffects]);

        // Reset counter on unmount
        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components with the ExternalLink component
        const mergedComponents = {
            a: ExternalLink,
            ...components,
        };

        return (
            <Streamdown
                className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)}
                components={mergedComponents}
                {...props}
            />
        );
    },
    (prevProps, nextProps) => prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming
);

Response.displayName = 'Response';
