import * as React from 'react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { CircleX, Trash2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';

interface ThreadDeleteButtonProps {
    /** Perform the actual deletion (called on confirm or Shift+click). */
    onDelete: () => void;
    /** Extra classes for positioning (e.g. a `right-*` offset) merged onto the button. */
    className?: string;
    /** Icon size in px. */
    iconSize?: number;
    /** Milliseconds before an un-confirmed delete auto-cancels. */
    confirmTimeoutMs?: number;
}

/**
 * Hover delete button with in-place confirmation. The first click arms the
 * button — the ✕ turns into an explicit solid-red "Delete" pill so it's obvious
 * what a second click does. That second click confirms and deletes. Moving the
 * pointer away, pressing Escape, or waiting `confirmTimeoutMs` cancels. Holding
 * Shift deletes immediately, bypassing confirmation.
 */
export function ThreadDeleteButton({ onDelete, className, iconSize = 14, confirmTimeoutMs = 3000 }: ThreadDeleteButtonProps) {
    const { t } = useI18n();
    const [confirming, setConfirming] = useState(false);
    const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const clearTimer = useCallback(() => {
        if (timerRef.current) {
            clearTimeout(timerRef.current);
            timerRef.current = null;
        }
    }, []);

    const cancel = useCallback(() => {
        clearTimer();
        setConfirming(false);
    }, [clearTimer]);

    // Clear any pending timer on unmount.
    useEffect(() => clearTimer, [clearTimer]);

    const handleClick = useCallback(
        (e: React.MouseEvent) => {
            e.stopPropagation();
            if (e.shiftKey || confirming) {
                cancel();
                onDelete();
                return;
            }
            setConfirming(true);
            clearTimer();
            timerRef.current = setTimeout(() => setConfirming(false), confirmTimeoutMs);
        },
        [confirming, onDelete, cancel, clearTimer, confirmTimeoutMs]
    );

    return (
        <button
            // Height is pinned to the resting ✕ size so arming only grows the
            // button horizontally (to fit the label) — never changes its height.
            style={{ height: iconSize + 8 }}
            className={cn(
                'absolute top-1/2 -translate-y-1/2 flex items-center justify-center cursor-pointer rounded-md transition-[opacity,color,background-color] duration-200',
                confirming
                    ? 'gap-1 px-1.5 bg-destructive text-white opacity-100 shadow-sm'
                    : 'px-1 text-muted-foreground/40 hover:text-destructive/75 opacity-0 group-hover:opacity-100',
                className
            )}
            onClick={handleClick}
            onMouseLeave={cancel}
            onKeyDown={e => {
                if (e.key === 'Escape') cancel();
            }}
            title={confirming ? t('common.confirmDelete') : t('common.delete')}
            aria-label={confirming ? t('common.confirmDelete') : t('common.delete')}
        >
            {confirming ? (
                <>
                    <Trash2 size={Math.max(11, iconSize - 2)} />
                    <span className="text-[10.5px] font-medium leading-none whitespace-nowrap">{t('common.delete')}</span>
                </>
            ) : (
                <CircleX size={iconSize} />
            )}
        </button>
    );
}
