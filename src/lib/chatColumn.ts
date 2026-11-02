// One conversation geometry for every chat pane: the Alma chat (pages/Chat.tsx,
// VirtualizedMessageList) and a herdr agent's chat (components/herdr/ChatView).
// They used to differ — herdr capped its messages and composer at a centered
// 880px column while an Alma chat fills the pane — so switching between an
// Alma thread and an agent made the conversation jump in width. Change the
// geometry here, never per pane.

/** The pane's own inset: the column and the composer start 12px from its left edge and the composer sits 12px off its bottom. */
export const CHAT_PANE_INSET = 'pl-3 pb-3';

/**
 * Each message row's gutter inside the scroller: 24px past the pane inset on the
 * left, and 39px on the right (15px keeps right-aligned user bubbles clear of
 * the scrollbar, plus the same 24px). It lives on the rows, not the scroller,
 * so the scrollbar stays at the pane's edge.
 */
export const CHAT_ROW_GUTTER = 'pl-6 pr-[39px]';

/** The composer's right inset; with CHAT_PANE_INSET it fills the pane's width. */
export const CHAT_COMPOSER_INSET = 'pr-2.5';
