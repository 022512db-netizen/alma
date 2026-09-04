export type PromptCaretPosition = {
    left: number;
    top: number;
};

type ResolvePromptCaretPositionOptions = {
    textarea: PromptCaretPosition;
    wrapper: PromptCaretPosition;
    mirror: PromptCaretPosition;
    measuredCaret: PromptCaretPosition;
    scrollLeft: number;
    scrollTop: number;
};

/** Convert the mirror measurement into coordinates inside the composer wrapper. */
export const resolvePromptCaretPosition = ({
    textarea,
    wrapper,
    mirror,
    measuredCaret,
    scrollLeft,
    scrollTop,
}: ResolvePromptCaretPositionOptions): PromptCaretPosition => ({
    left: textarea.left - wrapper.left + measuredCaret.left - mirror.left - scrollLeft,
    top: textarea.top - wrapper.top + measuredCaret.top - mirror.top - scrollTop,
});

/**
 * Vertical movement means the caret changed line or the textarea scrolled.
 * It must snap to its measured position; animating it makes the caret visibly
 * lag above the text while a long textarea scrolls.
 */
export const shouldSnapPromptCaret = (previous: PromptCaretPosition | null, next: PromptCaretPosition): boolean =>
    previous === null || Math.abs(previous.top - next.top) >= 0.5;
