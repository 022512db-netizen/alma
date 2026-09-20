// Bottom sheets for the phone. Two shapes:
//
//   PhoneSheet        — a card that slides up from the bottom edge and can be
//                       dragged down to dismiss (model picker, option lists).
//   PhoneActionSheet  — the iOS action sheet: a floating group of actions and
//                       a separate Cancel button, for "what do you want to do
//                       with this" moments (attach, message actions, confirms).
//
// Both portal to <body>, respect the home-indicator inset, and never use
// backdrop-filter (ios.css bans it for frame-rate reasons).

import { useEffect, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion, useDragControls, type PanInfo } from 'framer-motion';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

const SPRING = { type: 'spring', stiffness: 420, damping: 40, mass: 0.9 } as const;

interface PhoneSheetProps {
    open: boolean;
    onClose: () => void;
    title?: ReactNode;
    /** Trailing nav-bar control (e.g. Done). */
    trailing?: ReactNode;
    children: ReactNode;
    /** Sheet height as a CSS length; content scrolls inside. */
    height?: string;
    className?: string;
}

export function PhoneSheet({ open, onClose, title, trailing, children, height = '72dvh', className }: PhoneSheetProps) {
    const controls = useDragControls();
    useLockScroll(open);

    const onDragEnd = (_: unknown, info: PanInfo) => {
        if (info.offset.y > 96 || info.velocity.y > 600) onClose();
    };

    return createPortal(
        <AnimatePresence>
            {open && (
                <div className="fixed inset-0 z-[120]" role="dialog" aria-modal="true">
                    <motion.div
                        className="absolute inset-0 bg-black/40"
                        initial={{ opacity: 0 }}
                        animate={{ opacity: 1 }}
                        exit={{ opacity: 0 }}
                        transition={{ duration: 0.2 }}
                        onClick={onClose}
                    />
                    <motion.div
                        className={cn(
                            'absolute inset-x-0 bottom-0 flex flex-col overflow-hidden rounded-t-[22px] bg-popover text-popover-foreground shadow-[0_-8px_40px_rgba(0,0,0,0.25)]',
                            className
                        )}
                        style={{ height, maxHeight: 'calc(100dvh - env(safe-area-inset-top) - 24px)' }}
                        initial={{ y: '100%' }}
                        animate={{ y: 0 }}
                        exit={{ y: '100%' }}
                        transition={SPRING}
                        drag="y"
                        dragControls={controls}
                        dragListener={false}
                        dragConstraints={{ top: 0 }}
                        dragElastic={{ top: 0, bottom: 0.6 }}
                        onDragEnd={onDragEnd}
                    >
                        {/* Grabber + nav bar: the only drag handle, so the list below scrolls freely. */}
                        <div className="shrink-0 touch-none select-none" onPointerDown={e => controls.start(e)}>
                            <div className="mx-auto mt-2 h-[5px] w-9 rounded-full bg-muted-foreground/30" />
                            {(title || trailing) && (
                                <div className="flex h-11 items-center px-4">
                                    <div className="w-16" />
                                    <div className="flex-1 truncate text-center text-[16px] font-semibold">{title}</div>
                                    <div className="flex w-16 justify-end text-[16px] text-primary">{trailing}</div>
                                </div>
                            )}
                        </div>
                        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain" style={{ paddingBottom: 'max(env(safe-area-inset-bottom), 12px)' }}>
                            {children}
                        </div>
                    </motion.div>
                </div>
            )}
        </AnimatePresence>,
        document.body
    );
}

export interface PhoneAction {
    id: string;
    label: string;
    icon?: ReactNode;
    destructive?: boolean;
    disabled?: boolean;
    onSelect: () => void;
}

interface PhoneActionSheetProps {
    open: boolean;
    onClose: () => void;
    /** Small grey heading above the actions (the "are you sure" line). */
    title?: ReactNode;
    message?: ReactNode;
    actions: PhoneAction[];
}

export function PhoneActionSheet({ open, onClose, title, message, actions }: PhoneActionSheetProps) {
    const { t } = useI18n();
    useLockScroll(open);

    return createPortal(
        <AnimatePresence>
            {open && (
                <div className="fixed inset-0 z-[130]" role="dialog" aria-modal="true">
                    <motion.div
                        className="absolute inset-0 bg-black/40"
                        initial={{ opacity: 0 }}
                        animate={{ opacity: 1 }}
                        exit={{ opacity: 0 }}
                        transition={{ duration: 0.2 }}
                        onClick={onClose}
                    />
                    <motion.div
                        className="absolute inset-x-2 bottom-0 flex flex-col gap-2"
                        style={{ paddingBottom: 'max(env(safe-area-inset-bottom), 8px)' }}
                        initial={{ y: '110%' }}
                        animate={{ y: 0 }}
                        exit={{ y: '110%' }}
                        transition={SPRING}
                    >
                        <div className="overflow-hidden rounded-[14px] bg-popover text-popover-foreground">
                            {(title || message) && (
                                <div className="flex flex-col items-center gap-1 border-b border-border/60 px-4 py-3 text-center">
                                    {title && <div className="text-[13px] font-semibold text-muted-foreground">{title}</div>}
                                    {message && <div className="text-[13px] leading-5 text-muted-foreground">{message}</div>}
                                </div>
                            )}
                            {actions.map((a, i) => (
                                <button
                                    key={a.id}
                                    type="button"
                                    disabled={a.disabled}
                                    onClick={() => {
                                        onClose();
                                        // Let the sheet start leaving before the action's own UI appears.
                                        window.setTimeout(a.onSelect, 60);
                                    }}
                                    className={cn(
                                        'flex h-[56px] w-full items-center justify-center gap-2.5 px-4 text-[19px] active:bg-muted disabled:opacity-40',
                                        i !== 0 && 'border-t border-border/60',
                                        a.destructive ? 'text-destructive' : 'text-primary'
                                    )}
                                >
                                    {a.icon && <span className="flex h-6 w-6 items-center justify-center [&>svg]:h-[22px] [&>svg]:w-[22px]">{a.icon}</span>}
                                    <span>{a.label}</span>
                                </button>
                            ))}
                        </div>
                        <button
                            type="button"
                            onClick={onClose}
                            className="h-[56px] w-full rounded-[14px] bg-popover text-[19px] font-semibold text-primary active:bg-muted"
                        >
                            {t('phone.sheet.cancel', 'Cancel')}
                        </button>
                    </motion.div>
                </div>
            )}
        </AnimatePresence>,
        document.body
    );
}

/** Freeze the page behind an open sheet so a drag never scrolls the chat. */
function useLockScroll(active: boolean) {
    useEffect(() => {
        if (!active) return;
        const prev = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        return () => {
            document.body.style.overflow = prev;
        };
    }, [active]);
}
