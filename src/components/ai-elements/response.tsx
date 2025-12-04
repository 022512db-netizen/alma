'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useEffect, useRef } from 'react';
import { Streamdown } from 'streamdown';
import { typingSoundManager } from '@/lib/typingSounds';
import { useSettings } from '@/hooks/useSettings';

type ResponseProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
};

export const Response = memo(
    ({ className, isStreaming = false, ...props }: ResponseProps) => {
        const soundActiveRef = useRef(false);
        const previousContentRef = useRef(props.children);
        const contentLengthRef = useRef(0);
        const { settings } = useSettings();

        useEffect(() => {
            const currentContent = typeof props.children === 'string' ? props.children : '';
            const previousContent = typeof previousContentRef.current === 'string' ? previousContentRef.current : '';
            const contentChanged = currentContent !== previousContent;
            const contentIncreased = currentContent.length > previousContent.length;

            // Update content length
            contentLengthRef.current = currentContent.length;

            if (isStreaming && contentChanged && contentIncreased && settings?.chat.soundEffects) {
                const cfg = settings.chat.soundEffects;
                // Use text-driven mode for animalese to preserve cadence and map chars to phonemes
                if (cfg.style === 'animalese') {
                    const appended = currentContent.slice(previousContent.length);
                    // Start text-driven scheduler once
                    if (!soundActiveRef.current) {
                        typingSoundManager
                            .startTextStreaming(cfg)
                            .then(() => {
                                soundActiveRef.current = true;
                                typingSoundManager.enqueueText(appended);
                            })
                            .catch(err => console.warn('Failed to start animalese text sound:', err));
                    } else {
                        typingSoundManager.enqueueText(appended);
                    }
                } else {
                    // Legacy free-running mode for other styles
                    if (!soundActiveRef.current) {
                        typingSoundManager
                            .startStreaming(cfg)
                            .then(() => {
                                soundActiveRef.current = true;
                            })
                            .catch(err => {
                                console.warn('Failed to start typing sound:', err);
                            });
                    }
                }
            } else if (!isStreaming && soundActiveRef.current) {
                // Streaming finished - stop sound
                typingSoundManager.stopStreaming();
                soundActiveRef.current = false;
            }

            previousContentRef.current = props.children;
        }, [isStreaming, props.children, settings?.chat.soundEffects]);

        // Cleanup on unmount
        useEffect(() => {
            return () => {
                if (soundActiveRef.current) {
                    typingSoundManager.stopStreaming();
                    soundActiveRef.current = false;
                }
            };
        }, []);

        return (
            <Streamdown className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)} {...props} />
        );
    },
    (prevProps, nextProps) => prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming
);

Response.displayName = 'Response';
