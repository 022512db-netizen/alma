import * as React from 'react';
import { createPortal } from 'react-dom';
import { cn } from '@/lib/utils';

interface DialogProps {
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
    children: React.ReactNode;
}

interface DialogContentProps {
    className?: string;
    children: React.ReactNode;
}

interface DialogHeaderProps {
    className?: string;
    children: React.ReactNode;
}

interface DialogTitleProps {
    className?: string;
    children: React.ReactNode;
}

interface DialogDescriptionProps {
    className?: string;
    children: React.ReactNode;
}

interface DialogFooterProps {
    className?: string;
    children: React.ReactNode;
}

const DialogContext = React.createContext<{
    open: boolean;
    onOpenChange: (open: boolean) => void;
}>({
    open: false,
    onOpenChange: () => {},
});

export function Dialog({ open = false, onOpenChange, children }: DialogProps) {
    return <DialogContext.Provider value={{ open, onOpenChange: onOpenChange || (() => {}) }}>{children}</DialogContext.Provider>;
}

export function DialogTrigger({ children }: { children: React.ReactNode }) {
    const { onOpenChange } = React.useContext(DialogContext);

    return React.cloneElement(children as React.ReactElement, {
        onClick: () => onOpenChange(true),
    });
}

export function DialogContent({ className, children }: DialogContentProps) {
    const { open, onOpenChange } = React.useContext(DialogContext);
    const dialogRef = React.useRef<HTMLDivElement>(null);
    const [isVisible, setIsVisible] = React.useState(false);
    const [isAnimating, setIsAnimating] = React.useState(false);

    React.useEffect(() => {
        if (open) {
            setIsVisible(true);
            // Use double requestAnimationFrame to ensure browser renders initial state first.
            // rAF is not guaranteed to run: Chromium suspends it (and coalesces
            // timers) for an occluded/minimised window, so the entrance must have
            // a second, independent way to land or the dialog stays at opacity-0
            // forever. See the pointer-events note below for why that mattered.
            let cancelled = false;
            const reveal = () => {
                if (!cancelled) setIsAnimating(true);
            };
            requestAnimationFrame(() => {
                requestAnimationFrame(reveal);
            });
            const fallback = setTimeout(reveal, 80);
            return () => {
                cancelled = true;
                clearTimeout(fallback);
            };
        } else if (isVisible) {
            // Trigger exit animation
            setIsAnimating(false);
            const timer = setTimeout(() => {
                setIsVisible(false);
            }, 200); // Match animation duration
            return () => clearTimeout(timer);
        }
    }, [open, isVisible]);

    React.useEffect(() => {
        const handleEscape = (e: KeyboardEvent) => {
            // A layer above the dialog (Radix popover/select, cmdk) that
            // consumed this Escape marks it default-prevented; closing the
            // dialog underneath it would swallow the whole form.
            if (e.key === 'Escape' && !e.defaultPrevented) {
                onOpenChange(false);
            }
        };

        if (open) {
            document.addEventListener('keydown', handleEscape);
            document.body.style.overflow = 'hidden';
        }

        return () => {
            document.removeEventListener('keydown', handleEscape);
            document.body.style.overflow = '';
        };
    }, [open, onOpenChange]);

    if (!isVisible) return null;

    const dialogContent = (
        // An invisible dialog must never be interactive. This wrapper is a
        // full-screen fixed layer; while `isAnimating` is false the backdrop is
        // at opacity-0, and if it still swallowed clicks a stalled entrance or
        // exit animation would wedge the entire app behind a pane of glass
        // nobody can see (on Windows the sidebar "..." button is the only route
        // to Settings, so this read as "settings can't be clicked"). Tying
        // pointer-events to the same flag that drives opacity makes that
        // impossible: whatever stalls, the app underneath stays usable.
        <div className={cn('fixed inset-0 z-50 flex items-center justify-center', isAnimating ? 'pointer-events-auto' : 'pointer-events-none')}>
            {/* Backdrop */}
            <div
                className={cn('absolute inset-0 bg-black/30 backdrop-blur-[3px] transition-opacity duration-200', isAnimating ? 'opacity-100' : 'opacity-0')}
                onClick={() => onOpenChange(false)}
            />

            {/* Dialog */}
            <div
                ref={dialogRef}
                role="dialog"
                aria-modal="true"
                tabIndex={-1}
                className={cn(
                    'relative z-10 w-full max-w-md mx-4 rounded-xl',
                    // A soft, tight shadow: the backdrop and border already lift it.
                    'shadow-[0_8px_24px_-8px_rgba(0,0,0,0.14)] dark:shadow-[0_8px_24px_-8px_rgba(0,0,0,0.4)]',
                    'bg-white text-gray-800 border border-gray-200/60',
                    'dark:bg-neutral-800 dark:text-gray-100 dark:border-neutral-700/50',
                    'max-h-[90vh] overflow-y-auto',
                    'outline-none',
                    'transition-all duration-200',
                    isAnimating ? 'opacity-100 scale-100' : 'opacity-0 scale-95',
                    className
                )}
            >
                {children}
            </div>
        </div>
    );

    // Use portal to render dialog at document body level
    // This ensures the dialog is not constrained by parent overflow/positioning
    return createPortal(dialogContent, document.body);
}

export function DialogHeader({ className, children }: DialogHeaderProps) {
    return <div className={cn('flex flex-col space-y-1.5 px-5 pt-5 pb-3', className)}>{children}</div>;
}

export function DialogTitle({ className, children }: DialogTitleProps) {
    return <h3 className={cn('text-base font-medium leading-none tracking-tight text-gray-700 dark:text-gray-200', className)}>{children}</h3>;
}

export function DialogDescription({ className, children }: DialogDescriptionProps) {
    return <p className={cn('text-sm text-gray-500 dark:text-gray-400', className)}>{children}</p>;
}

export function DialogFooter({ className, children }: DialogFooterProps) {
    return <div className={cn('flex flex-col-reverse sm:flex-row sm:justify-end sm:space-x-2 px-5 pb-5 pt-3', className)}>{children}</div>;
}
