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
export const shouldSnapPromptCaret = (previous: PromptCaretPosition | null, next: PromptCaretPosition, keyboardNavigation = false): boolean =>
    previous === null || keyboardNavigation || Math.abs(previous.top - next.top) >= 0.5;

/**
 * Keys that move the caret (or delete around it) on key repeat. A 120ms glide
 * per press never catches up with a held key, so the painted caret lags the
 * real one by a character or two — on a CJK line wrap that is a whole line.
 */
export const isPromptCaretNavigationKey = (key: string): boolean =>
    key === 'ArrowLeft' ||
    key === 'ArrowRight' ||
    key === 'ArrowUp' ||
    key === 'ArrowDown' ||
    key === 'Home' ||
    key === 'End' ||
    key === 'PageUp' ||
    key === 'PageDown' ||
    key === 'Backspace' ||
    key === 'Delete';

/** Line count changed in either direction: a one-char-wide guess would land on the wrong line. */
export const promptLineCountChanged = (previous: string, next: string): boolean => previous.split('\n').length !== next.split('\n').length;

/**
 * Typography properties the offscreen mirror must copy from the textarea so both
 * break lines at the same points. Notably `line-break` (CJK kinsoku: a closing
 * 」 may not start a line) and `unicode-bidi`, which a contenteditable div gets
 * different UA defaults for.
 */
export const PROMPT_CARET_MIRROR_TYPOGRAPHY = [
    'font-family',
    'font-size',
    'font-weight',
    'font-style',
    'font-stretch',
    'font-variant',
    'font-feature-settings',
    'font-variation-settings',
    'font-kerning',
    'letter-spacing',
    'word-spacing',
    'text-transform',
    'text-indent',
    'text-rendering',
    'tab-size',
    'direction',
    'unicode-bidi',
    'line-break',
    'word-break',
    'hyphens',
    'padding',
    'border',
    'box-sizing',
] as const;
