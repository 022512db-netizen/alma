import type { RefObject } from 'react';

import type { ToolGroupSummaryText } from '@/lib/toolGroupSummary';

interface UseToolGroupSummaryArgs {
    messageId: string;
    toolCallIds: string[];
    /** Whether the group is finalized (message no longer streaming). */
    sealed: boolean;
    /** Master switch (e.g. group has a header worth titling). */
    enabled: boolean;
    /** Retained for caller API compatibility; history rendering is read-only. */
    anchorRef?: RefObject<HTMLElement | null>;
}

/**
 * Tool-group headers are derived locally by `computeToolGroupSummary`.
 * Rendering or scrolling history is a read-only operation and must never
 * trigger a model request for decorative copy.
 */
export function useToolGroupSummary(_args: UseToolGroupSummaryArgs): ToolGroupSummaryText | null {
    return null;
}

/** Pick the best localized title for the active UI language. */
export function pickToolGroupTitle(summaries: ToolGroupSummaryText | null, language: string): string | null {
    if (!summaries) return null;
    const lang = language.toLowerCase();
    if (lang.startsWith('zh')) return summaries.zh || summaries.en;
    if (lang.startsWith('ja')) return summaries.ja || summaries.en;
    return summaries.en;
}
