import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';
import { usePostHog } from 'posthog-js/react';
import { useSettings } from '@/hooks';

export function PostHogPageView() {
    const location = useLocation();
    const posthog = usePostHog();
    const { settings } = useSettings();

    // Sync analytics opt-out preference with PostHog
    useEffect(() => {
        if (!posthog) return;
        const enabled = settings?.general?.analyticsEnabled !== false;
        if (enabled) {
            posthog.opt_in_capturing();
        } else {
            posthog.opt_out_capturing();
        }
    }, [posthog, settings?.general?.analyticsEnabled]);

    useEffect(() => {
        if (posthog && !posthog.has_opted_out_capturing()) {
            posthog.capture('$pageview', {
                $current_url: location.pathname + location.search + location.hash,
            });
        }
    }, [location, posthog]);

    return null;
}
