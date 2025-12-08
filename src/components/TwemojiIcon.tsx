import { useEffect, useRef } from 'react';
import twemoji from 'twemoji';

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

interface TwemojiIconProps {
    emoji: string;
    className?: string;
}

export function TwemojiIcon({ emoji, className }: TwemojiIconProps) {
    const ref = useRef<HTMLSpanElement>(null);

    useEffect(() => {
        if (ref.current) {
            twemoji.parse(ref.current, TWEMOJI_OPTIONS);
        }
    }, [emoji]);

    return (
        <span ref={ref} className={`inline-flex items-center justify-center ${className || ''}`}>
            {emoji}
        </span>
    );
}
