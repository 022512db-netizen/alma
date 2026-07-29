import { usePostHog } from 'posthog-js/react';
import { useCallback } from 'react';

// Event names for analytics
export const AnalyticsEvents = {
    // Provider events
    PROVIDER_BUILTIN_ACTIVATED: 'provider_builtin_activated',
    PROVIDER_CUSTOM_ADDED: 'provider_custom_added',

    // QuickChat events
    QUICK_CHAT_OPENED: 'quick_chat_opened',

    // Thread events
    THREAD_CREATED: 'thread_created',

    // Message events
    MESSAGE_SENT: 'message_sent',
    GENERATION_COMPLETED: 'generation_completed',
    // Fired by ChatLayout's VanishGuard when a state transition illegally
    // dropped messages and had to be self-healed (see threadStateLedger).
    // Any occurrence is a P0 bug in whatever produced the transition.
    THREAD_MESSAGES_VANISH_GUARD_TRIGGERED: 'thread_messages_vanish_guard_triggered',
    // A thread route sat with no live state (endless "Loading...") until the
    // watchdog forced a stamped refetch — every capture is a gate bug in the
    // route-entry seeding flow (ChatLayout).
    THREAD_LOADING_WATCHDOG_TRIGGERED: 'thread_loading_watchdog_triggered',

    // Memory events
    MEMORY_SETTINGS_VIEWED: 'memory_settings_viewed',
    MEMORY_SEARCHED: 'memory_searched',
    MEMORY_ADDED: 'memory_added',
    MEMORY_EMBEDDING_REBUILD_CLICKED: 'memory_embedding_rebuild_clicked',
    MEMORY_CARD_VIEWED: 'memory_card_viewed',

    // Prompt App events
    PROMPT_APP_RUNNER_OPENED: 'prompt_app_runner_opened',
    PROMPT_APP_CREATED: 'prompt_app_created',
    PROMPT_APP_GENERATE_CLICKED: 'prompt_app_generate_clicked',
} as const;

export type AnalyticsEvent = (typeof AnalyticsEvents)[keyof typeof AnalyticsEvents];

export function useAnalytics() {
    const posthog = usePostHog();

    const track = useCallback(
        (event: AnalyticsEvent, properties?: Record<string, unknown>) => {
            if (posthog) {
                posthog.capture(event, properties);
            }
        },
        [posthog]
    );

    return { track };
}
