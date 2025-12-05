import { useEffect, useState, useCallback } from 'react';
import { cn } from '@/lib/utils';

interface ThreadTitleProps {
    title: string;
    isGenerating: boolean;
    newTitle?: string;
    onAnimationComplete?: () => void;
}

type AnimationPhase = 'idle' | 'thinking' | 'deleting' | 'typing';

const CHAR_DELETE_DELAY = 30; // ms per character deletion
const CHAR_TYPE_DELAY = 40; // ms per character typing
const THINKING_MIN_DURATION = 500; // minimum thinking animation duration

export function ThreadTitle({ title, isGenerating, newTitle, onAnimationComplete }: ThreadTitleProps) {
    const [displayText, setDisplayText] = useState(title);
    const [phase, setPhase] = useState<AnimationPhase>('idle');
    const [thinkingStartTime, setThinkingStartTime] = useState<number | null>(null);

    // Start thinking animation when generation begins
    useEffect(() => {
        if (isGenerating && phase === 'idle') {
            setPhase('thinking');
            setThinkingStartTime(Date.now());
        }
    }, [isGenerating, phase]);

    // Handle the delete -> type animation when newTitle arrives
    const startTypewriterAnimation = useCallback(() => {
        if (!newTitle || newTitle === displayText) {
            setPhase('idle');
            onAnimationComplete?.();
            return;
        }

        // Start deletion animation
        setPhase('deleting');
        let currentText = displayText;
        let deleteIndex = currentText.length;

        const deleteInterval = setInterval(() => {
            if (deleteIndex > 0) {
                deleteIndex--;
                currentText = currentText.slice(0, deleteIndex);
                setDisplayText(currentText);
            } else {
                clearInterval(deleteInterval);
                // Start typing animation
                setPhase('typing');
                let typeIndex = 0;

                const typeInterval = setInterval(() => {
                    if (typeIndex < newTitle.length) {
                        typeIndex++;
                        setDisplayText(newTitle.slice(0, typeIndex));
                    } else {
                        clearInterval(typeInterval);
                        setPhase('idle');
                        onAnimationComplete?.();
                    }
                }, CHAR_TYPE_DELAY);
            }
        }, CHAR_DELETE_DELAY);
    }, [displayText, newTitle, onAnimationComplete]);

    // When newTitle arrives, wait for minimum thinking duration then start typewriter
    useEffect(() => {
        if (newTitle && phase === 'thinking' && thinkingStartTime) {
            const elapsed = Date.now() - thinkingStartTime;
            const remainingThinkingTime = Math.max(0, THINKING_MIN_DURATION - elapsed);

            const timer = setTimeout(() => {
                startTypewriterAnimation();
            }, remainingThinkingTime);

            return () => clearTimeout(timer);
        }
    }, [newTitle, phase, thinkingStartTime, startTypewriterAnimation]);

    // If generation stops without a new title, return to idle
    useEffect(() => {
        if (!isGenerating && !newTitle && phase === 'thinking') {
            setPhase('idle');
            setThinkingStartTime(null);
        }
    }, [isGenerating, newTitle, phase]);

    // Update display text if title changes externally (not during animation)
    useEffect(() => {
        if (phase === 'idle' && title !== displayText && !newTitle) {
            setDisplayText(title);
        }
    }, [title, displayText, phase, newTitle]);

    return (
        <span
            className={cn('truncate text-sm font-medium transition-all duration-200', phase === 'thinking' && 'fleeting highlight')}
            style={phase === 'thinking' ? { animationDuration: '1.6s' } : undefined}
        >
            {displayText}
            {(phase === 'deleting' || phase === 'typing') && (
                <span className="inline-block w-[2px] h-[1em] bg-foreground ml-[1px] animate-blink align-middle" />
            )}
        </span>
    );
}
