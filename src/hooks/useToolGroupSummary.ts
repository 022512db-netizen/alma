import { useEffect, useState } from 'react';

import { chatApiClient } from '@/services/chatApiClient';
import { toolGroupSegmentKey, type ToolGroupSummaryText } from '@/lib/toolGroupSummary';

// Process-wide caches so a group's model summary is fetched once and shared
// across virtual-list unmount/remount cycles and across identical groups.
const summaryCache = new Map<string, ToolGroupSummaryText>();
const inFlight = new Set<string>();

interface UseToolGroupSummaryArgs {
    messageId: string;
    toolCallIds: string[];
    /** Only fetch once the group is finalized (message no longer streaming). */
    sealed: boolean;
    /** Master switch (e.g. group has a header worth titling). */
    enabled: boolean;
}

/**
 * Resolve the model-generated, localized title for a group of tool calls.
 * Returns null until (and unless) one is available — callers fall back to the
 * deterministic client-side phrase. Triggers generation lazily server-side and
 * updates live via the 'tool_group_summary' thread-sync broadcast.
 */
export function useToolGroupSummary({ messageId, toolCallIds, sealed, enabled }: UseToolGroupSummaryArgs): ToolGroupSummaryText | null {
    const segmentKey = toolGroupSegmentKey(toolCallIds);
    const [summaries, setSummaries] = useState<ToolGroupSummaryText | null>(() => summaryCache.get(segmentKey) ?? null);

    useEffect(() => {
        if (!enabled || !sealed || toolCallIds.length < 1) return;

        const cached = summaryCache.get(segmentKey);
        if (cached) {
            setSummaries(cached);
            return;
        }

        let active = true;
        const apply = (next: ToolGroupSummaryText) => {
            summaryCache.set(segmentKey, next);
            if (active) setSummaries(next);
        };

        // Listen for the async broadcast (covers the generate-then-push path).
        const unsubscribe = chatApiClient.addThreadListener(message => {
            if (message.type === 'tool_group_summary' && message.data?.segmentKey === segmentKey && message.data?.summaries) {
                apply(message.data.summaries as ToolGroupSummaryText);
            }
        });

        // Fire the get-or-generate request once per segment key across the app.
        if (!inFlight.has(segmentKey)) {
            inFlight.add(segmentKey);
            chatApiClient
                .ensureToolGroupSummary(messageId, toolCallIds, segmentKey)
                .then(result => {
                    if (result?.summaries) apply(result.summaries);
                })
                .catch(() => {
                    /* keep deterministic fallback */
                })
                .finally(() => inFlight.delete(segmentKey));
        }

        return () => {
            active = false;
            unsubscribe();
        };
        // toolCallIds identity changes are captured by segmentKey.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [segmentKey, sealed, enabled, messageId]);

    return summaries;
}

/** Pick the best localized title for the active UI language. */
export function pickToolGroupTitle(summaries: ToolGroupSummaryText | null, language: string): string | null {
    if (!summaries) return null;
    const lang = language.toLowerCase();
    if (lang.startsWith('zh')) return summaries.zh || summaries.en;
    if (lang.startsWith('ja')) return summaries.ja || summaries.en;
    return summaries.en;
}
