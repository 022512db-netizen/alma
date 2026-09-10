import { useEffect, useState, type RefObject } from 'react';

import { chatApiClient } from '@/services/chatApiClient';
import { toolGroupSegmentKey, type ToolGroupSummaryText } from '@/lib/toolGroupSummary';

// Process-wide caches so a group's model summary is fetched once and shared
// across virtual-list unmount/remount cycles and across identical groups.
const summaryCache = new Map<string, ToolGroupSummaryText>();
const inFlight = new Set<string>();
// Segments already asked for once this session — kept even after the request
// settles. `inFlight` alone re-opens the door on every unmount/remount, so a
// group whose generation failed server-side (a rate-limited or misconfigured
// tool model is exactly the case where that happens) would re-enqueue an LLM
// call every time the reader scrolled back to it. One ask per group per
// session; the deterministic client-side phrase covers the rest.
const requested = new Set<string>();

/**
 * True once the element has been (near) the viewport at least once.
 *
 * The group title is decorative — the deterministic phrase is already on
 * screen — but generating it costs one small-model call per group, and a
 * message can carry a dozen groups. Asking for all of them at mount meant
 * opening an old thread fired a burst of tool-model calls for history the
 * reader never looked at (user report: "刚刚就点开一个会话，后台就跑了11次工具
 * 模型"), which on a free-tier tool model is also enough to trip its rate
 * limit. Ask only for the groups the reader actually reaches.
 */
function useHasBeenVisible(ref: RefObject<HTMLElement | null> | undefined): boolean {
    const [seen, setSeen] = useState(() => !ref);

    useEffect(() => {
        if (seen || !ref) return;
        const el = ref.current;
        if (!el) return;
        if (typeof IntersectionObserver === 'undefined') {
            setSeen(true);
            return;
        }
        const observer = new IntersectionObserver(
            entries => {
                if (entries.some(entry => entry.isIntersecting)) {
                    setSeen(true);
                    observer.disconnect();
                }
            },
            // A little lead-in so a title is usually ready by the time the
            // group is actually read, without prefetching the whole thread.
            { rootMargin: '200px 0px' }
        );
        observer.observe(el);
        return () => observer.disconnect();
    }, [ref, seen]);

    return seen;
}

interface UseToolGroupSummaryArgs {
    messageId: string;
    toolCallIds: string[];
    /** Only fetch once the group is finalized (message no longer streaming). */
    sealed: boolean;
    /** Master switch (e.g. group has a header worth titling). */
    enabled: boolean;
    /**
     * The group's root element. Generation waits until it has been near the
     * viewport — see useHasBeenVisible. Omit only where there is no element to
     * observe; then the request fires as soon as the group is sealed.
     */
    anchorRef?: RefObject<HTMLElement | null>;
}

/**
 * Resolve the model-generated, localized title for a group of tool calls.
 * Returns null until (and unless) one is available — callers fall back to the
 * deterministic client-side phrase. Triggers generation lazily server-side and
 * updates live via the 'tool_group_summary' thread-sync broadcast.
 */
export function useToolGroupSummary({ messageId, toolCallIds, sealed, enabled, anchorRef }: UseToolGroupSummaryArgs): ToolGroupSummaryText | null {
    const segmentKey = toolGroupSegmentKey(toolCallIds);
    const [summaries, setSummaries] = useState<ToolGroupSummaryText | null>(() => summaryCache.get(segmentKey) ?? null);
    const hasBeenVisible = useHasBeenVisible(anchorRef);

    useEffect(() => {
        if (!enabled || !sealed || !hasBeenVisible || toolCallIds.length < 1) return;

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
        if (!inFlight.has(segmentKey) && !requested.has(segmentKey)) {
            inFlight.add(segmentKey);
            requested.add(segmentKey);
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
    }, [segmentKey, sealed, enabled, hasBeenVisible, messageId]);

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
