import { useEffect, useState, useCallback, useRef, useLayoutEffect } from 'react';
import { cn } from '@/lib/utils';
import { spawnTitleDeleteDust } from '@/lib/titleDeleteDust';

interface ThreadTitleProps {
    title: string;
    isGenerating: boolean;
    newTitle?: string;
    onAnimationComplete?: () => void;
    disableShimmer?: boolean;
}

type AnimationPhase = 'idle' | 'thinking' | 'deleting' | 'typing';

const CHAR_DELETE_DELAY = 85; // ms per character deletion
const CHAR_TYPE_DELAY = 95; // ms per character typing
const THINKING_MIN_DURATION = 500; // minimum thinking animation duration

// Easing function for smooth animation timing
const easeOutQuart = (t: number): number => 1 - Math.pow(1 - t, 4);
const easeInQuart = (t: number): number => t * t * t * t;

export function ThreadTitle({ title, isGenerating, newTitle, onAnimationComplete, disableShimmer = false }: ThreadTitleProps) {
    const [displayText, setDisplayText] = useState(title);
    const [phase, setPhase] = useState<AnimationPhase>('idle');
    const [thinkingStartTime, setThinkingStartTime] = useState<number | null>(null);
    const [caretVisible, setCaretVisible] = useState(false);
    const [trailDirection, setTrailDirection] = useState<'shrink' | 'grow' | null>(null);
    const [caretPosition, setCaretPosition] = useState(0);
    const animationFrameRef = useRef<number | null>(null);
    const containerRef = useRef<HTMLSpanElement>(null);
    const textRef = useRef<HTMLSpanElement>(null);

    // Start thinking animation when generation begins
    useEffect(() => {
        if (isGenerating && phase === 'idle') {
            setPhase('thinking');
            setThinkingStartTime(Date.now());
        }
    }, [isGenerating, phase]);

    // Update caret position based on text's right edge within the container.
    // Using offsetLeft + offsetWidth (instead of just offsetWidth) keeps the caret
    // correctly anchored when the parent applies text-align:center (e.g. macOS TitleBar).
    useLayoutEffect(() => {
        if (textRef.current && caretVisible) {
            const textRight = textRef.current.offsetLeft + textRef.current.offsetWidth;
            setCaretPosition(textRight);
        }
    }, [displayText, caretVisible]);

    // Smooth animation using requestAnimationFrame
    const animateTypewriter = useCallback((fromText: string, toText: string, onComplete: () => void) => {
        const deleteLength = fromText.length;
        const typeLength = toText.length;
        const totalDeleteTime = deleteLength * CHAR_DELETE_DELAY;
        const totalTypeTime = typeLength * CHAR_TYPE_DELAY;

        let startTime: number | null = null;
        let currentPhase: 'deleting' | 'typing' = 'deleting';
        let lastCharsToShow = fromText.length;

        setCaretVisible(true);
        setTrailDirection('shrink');

        const animate = (timestamp: number) => {
            if (!startTime) startTime = timestamp;
            const elapsed = timestamp - startTime;

            if (currentPhase === 'deleting') {
                // Apply easing for smooth deceleration at the end
                const progress = Math.min(elapsed / totalDeleteTime, 1);
                const easedProgress = easeInQuart(progress);
                const charsToShow = Math.round(deleteLength * (1 - easedProgress));
                if (charsToShow !== lastCharsToShow) {
                    // Disintegrate the batch of characters removed this frame:
                    // measure BEFORE the state update so the text's right edge
                    // still includes the glyphs that are about to vanish.
                    if (textRef.current && containerRef.current) {
                        spawnTitleDeleteDust(textRef.current, containerRef.current, fromText.slice(charsToShow, lastCharsToShow));
                    }
                    lastCharsToShow = charsToShow;
                    setDisplayText(fromText.slice(0, charsToShow));
                }

                if (progress >= 1) {
                    currentPhase = 'typing';
                    startTime = timestamp;
                    lastCharsToShow = 0;
                    setPhase('typing');
                    setTrailDirection('grow');
                }
            } else {
                // Typing phase with easing for smooth acceleration at start
                const progress = Math.min(elapsed / totalTypeTime, 1);
                const easedProgress = easeOutQuart(progress);
                const charsToShow = Math.round(typeLength * easedProgress);
                if (charsToShow !== lastCharsToShow) {
                    lastCharsToShow = charsToShow;
                    setDisplayText(toText.slice(0, charsToShow));
                }

                if (progress >= 1) {
                    setCaretVisible(false);
                    setTrailDirection(null);
                    onComplete();
                    return;
                }
            }

            animationFrameRef.current = requestAnimationFrame(animate);
        };

        animationFrameRef.current = requestAnimationFrame(animate);
    }, []);

    // Handle the delete -> type animation when newTitle arrives
    const startTypewriterAnimation = useCallback(() => {
        if (!newTitle || newTitle === displayText) {
            setPhase('idle');
            onAnimationComplete?.();
            return;
        }

        setPhase('deleting');
        animateTypewriter(displayText, newTitle, () => {
            setPhase('idle');
            onAnimationComplete?.();
        });
    }, [displayText, newTitle, onAnimationComplete, animateTypewriter]);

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
        // Also handle direct animation trigger when idle (e.g., manual rename)
        if (newTitle && phase === 'idle' && newTitle !== displayText) {
            startTypewriterAnimation();
        }
    }, [newTitle, phase, thinkingStartTime, startTypewriterAnimation, displayText]);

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

    // Cleanup animation frame on unmount
    useEffect(() => {
        return () => {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
            }
        };
    }, []);

    return (
        <span
            ref={containerRef}
            className={cn(
                'block truncate text-sm font-medium transition-all duration-200 relative',
                phase === 'thinking' && !disableShimmer && 'shimmer-text shimmer-text-active',
                phase === 'thinking' && disableShimmer && 'thread-title-thinking'
            )}
        >
            <span ref={textRef} className="thread-title-text">
                {/* Zero-width space when the typewriter has deleted every
                    character: an empty inline child leaves the block with no
                    line box, so the row height would collapse for a frame and
                    snap back (visible as a jolt in the virtualized sidebar). */}
                {displayText || '\u200B'}
            </span>
            {caretVisible && (
                <span
                    className={cn('thread-title-caret', trailDirection === 'shrink' && 'trail-shrink', trailDirection === 'grow' && 'trail-grow')}
                    style={{ transform: `translateX(${caretPosition}px)` }}
                />
            )}
        </span>
    );
}
