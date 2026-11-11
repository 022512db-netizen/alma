import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy } from 'lucide-react';
import { writeTextToClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';

/**
 * A command shown in Settings that copies itself on click. A bare `<code>`
 * left the user selecting it by hand to paste into a terminal (X report).
 * `block` lays it out as its own line; inline otherwise.
 */
export function CopyableCode({ text, block, className }: { text: string; block?: boolean; className?: string }) {
    const { t } = useTranslation();
    const [copied, setCopied] = useState(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    useEffect(() => () => clearTimeout(timer.current), []);

    const copy = async () => {
        if (!(await writeTextToClipboard(text))) return;
        setCopied(true);
        clearTimeout(timer.current);
        timer.current = setTimeout(() => setCopied(false), 1500);
    };

    const Icon = copied ? Check : Copy;
    return (
        <button
            type="button"
            onClick={copy}
            title={copied ? t('common.copied', 'Copied') : t('common.copy', 'Copy')}
            className={cn(
                'group cursor-pointer items-center gap-1.5 rounded bg-muted px-1 text-left font-mono text-foreground transition-colors duration-150 ease-[ease] hover:bg-muted/70 active:scale-[.97]',
                block ? 'flex w-full justify-between px-2 py-1' : 'inline-flex align-baseline',
                className
            )}
        >
            <code className={cn(block && 'min-w-0 break-all')}>{text}</code>
            <Icon
                className={cn(
                    'size-3 shrink-0 transition-opacity duration-150',
                    copied ? 'text-emerald-600 opacity-100' : 'opacity-40 group-hover:opacity-100'
                )}
                aria-hidden
            />
        </button>
    );
}
