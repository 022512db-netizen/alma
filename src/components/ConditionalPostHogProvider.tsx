import { type ReactNode } from 'react';
import { PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';
import { useSettings } from '@/hooks';

// Conditionally initialises the PostHog provider based on the user's
// analytics preference. Must be rendered inside SWRConfig so it can
// call useSettings(). PostHogProvider is only mounted once settings
// have finished loading AND analyticsEnabled !== false, preventing any
// connection to us.i.posthog.com when telemetry is disabled.
export function ConditionalPostHogProvider({ children }: { children: ReactNode }) {
    const { settings, isLoading } = useSettings();

    if (!isPostHogConfigured() || isLoading || settings?.general?.analyticsEnabled === false) {
        return <>{children}</>;
    }

    const { apiKey, options } = getPostHogConfig();
    return (
        <PostHogProvider apiKey={apiKey} options={options}>
            {children}
        </PostHogProvider>
    );
}
