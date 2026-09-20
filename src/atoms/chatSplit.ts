import { atom } from 'jotai';
import type { ChatSplit } from '@/lib/chatSplit';

/**
 * The second conversation pane open beside (or under) the routed one, if any.
 * Window-wide: it survives navigating the primary pane to another thread,
 * the way a split editor keeps its other half.
 */
export const chatSplitAtom = atom<ChatSplit | null>(null);
