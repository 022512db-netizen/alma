'use client';

import * as React from 'react';
import * as CollapsiblePrimitive from '@radix-ui/react-collapsible';

// Root + Trigger are Radix (asChild, aria wiring, keyboard). Content is ours:
// Radix's CollapsibleContent runs a useLayoutEffect on mount that calls
// getBoundingClientRect() to expose --radix-collapsible-content-height, which
// nothing in this app uses. Inside a React commit that read forces a full
// synchronous layout, and a tool-heavy message card mounts dozens of
// collapsibles at once — on long threads it was 60–100 ms of forced layout per
// card the virtual list scrolled into view. We keep the same contract
// (data-state, unmount when closed, exit animation allowed to finish) without
// ever measuring.

interface CollapsibleContextValue {
    open: boolean;
    disabled?: boolean;
}

const CollapsibleContext = React.createContext<CollapsibleContextValue>({ open: false });

type CollapsibleProps = React.ComponentProps<typeof CollapsiblePrimitive.Root>;

function Collapsible({ open: openProp, defaultOpen, onOpenChange, disabled, ...props }: CollapsibleProps) {
    const [uncontrolledOpen, setUncontrolledOpen] = React.useState(!!defaultOpen);
    const isControlled = openProp !== undefined;
    const open = isControlled ? !!openProp : uncontrolledOpen;
    const handleOpenChange = React.useCallback(
        (next: boolean) => {
            if (!isControlled) setUncontrolledOpen(next);
            onOpenChange?.(next);
        },
        [isControlled, onOpenChange]
    );
    const ctx = React.useMemo(() => ({ open, disabled }), [open, disabled]);
    return (
        <CollapsibleContext.Provider value={ctx}>
            <CollapsiblePrimitive.Root data-slot="collapsible" open={open} onOpenChange={handleOpenChange} disabled={disabled} {...props} />
        </CollapsibleContext.Provider>
    );
}

function CollapsibleTrigger({ ...props }: React.ComponentProps<typeof CollapsiblePrimitive.CollapsibleTrigger>) {
    return <CollapsiblePrimitive.CollapsibleTrigger data-slot="collapsible-trigger" {...props} />;
}

type CollapsibleContentProps = React.ComponentProps<'div'> & {
    /** Keep children mounted while closed (matches the Radix prop). */
    forceMount?: boolean;
};

function CollapsibleContent({ forceMount, children, style, ...props }: CollapsibleContentProps) {
    const { open, disabled } = React.useContext(CollapsibleContext);
    // Presence: stay mounted through the closing animation (consumers use
    // tw-animate `data-[state=closed]:...` classes), then unmount.
    const [present, setPresent] = React.useState(open);
    const ref = React.useRef<HTMLDivElement>(null);
    if (open && !present) setPresent(true);
    // Entry/exit animations are for the USER toggling the section. A section
    // that mounts already open — every tool card the virtual list scrolls into
    // view — must appear settled: replaying `animate-in slide-in-from-top-2`
    // on each mount reads as content flickering while scrolling. Suppress
    // until the first real toggle.
    const initialOpenRef = React.useRef(open);
    const toggledRef = React.useRef(false);
    if (open !== initialOpenRef.current) toggledRef.current = true;
    const suppressAnimation = !toggledRef.current;

    React.useEffect(() => {
        if (open || !present) return;
        const node = ref.current;
        if (!node) {
            setPresent(false);
            return;
        }
        const animating = getComputedStyle(node).animationName !== 'none';
        if (!animating) {
            setPresent(false);
            return;
        }
        let done = false;
        const finish = () => {
            if (done) return;
            done = true;
            setPresent(false);
        };
        node.addEventListener('animationend', finish);
        node.addEventListener('animationcancel', finish);
        const fallback = window.setTimeout(finish, 600);
        return () => {
            node.removeEventListener('animationend', finish);
            node.removeEventListener('animationcancel', finish);
            window.clearTimeout(fallback);
        };
    }, [open, present]);

    if (!present && !forceMount) return null;
    return (
        <div
            ref={ref}
            data-slot="collapsible-content"
            data-state={open ? 'open' : 'closed'}
            data-disabled={disabled ? '' : undefined}
            hidden={!present && !!forceMount}
            style={suppressAnimation ? { ...style, animation: 'none' } : style}
            {...props}
        >
            {children}
        </div>
    );
}

export { Collapsible, CollapsibleTrigger, CollapsibleContent };
