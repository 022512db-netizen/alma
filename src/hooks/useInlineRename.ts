import { useCallback, useEffect, useRef, type RefObject } from 'react';

/**
 * While a sidebar title is being renamed, any press outside the input ends the edit
 * (submits). A blur alone missed presses on the window drag strip and other spots
 * that never take focus, so the input stayed selected (Discord report: "点击其他地方
 * 输入框还是被持续选中").
 */
export function useRenameOutsidePress(editing: boolean, inputRef: RefObject<HTMLInputElement | null>, onSubmit: () => void) {
    const submitRef = useRef(onSubmit);
    submitRef.current = onSubmit;
    useEffect(() => {
        if (!editing) return;
        const onPress = (e: PointerEvent) => {
            const input = inputRef.current;
            if (!input || (e.target instanceof Node && input.contains(e.target))) return;
            // Still focused: blurring runs the input's own submit path (once).
            if (document.activeElement === input) input.blur();
            else submitRef.current();
        };
        document.addEventListener('pointerdown', onPress, true);
        return () => document.removeEventListener('pointerdown', onPress, true);
    }, [editing, inputRef]);
}

/**
 * Whether a blur on the rename input means the user left it. A virtualizer re-render
 * that remounts the row blurs the old element; then the ref already points at the new
 * input (or the old one is detached) and focus should move there instead.
 */
export function isRealRenameBlur(blurred: HTMLInputElement, inputRef: RefObject<HTMLInputElement | null>) {
    return blurred.isConnected && inputRef.current === blurred;
}

/** A double-click whose first click opened the thread is not a rename (a fast "open" misfires). */
const OPEN_THEN_DOUBLE_CLICK_MS = 600;

/**
 * Double-click renames only a thread that was already open. Users double-click to open
 * a conversation out of habit, and that used to drop them into rename mode.
 */
export function useDoubleClickRenameGuard() {
    const openedRef = useRef<{ id: string; at: number } | null>(null);
    const noteClick = useCallback((threadId: string, wasActive: boolean) => {
        // The pair's second click lands on the now-open thread; keep the record (it expires by time).
        if (!wasActive) openedRef.current = { id: threadId, at: Date.now() };
    }, []);
    const allowsRename = useCallback((threadId: string) => {
        const opened = openedRef.current;
        return !(opened && opened.id === threadId && Date.now() - opened.at < OPEN_THEN_DOUBLE_CLICK_MS);
    }, []);
    return { noteClick, allowsRename };
}
