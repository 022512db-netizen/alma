import * as Sentry from '@sentry/electron/renderer';
import posthog from 'posthog-js';
import { PostHogProvider as PHProvider } from 'posthog-js/react';

// Get app version from electron
async function getAppVersion(): Promise<string> {
    try {
        const info = await window.ipcRenderer.invoke('app-get-info');
        return info?.version || 'unknown';
    } catch {
        return 'unknown';
    }
}

// Initialize Sentry for renderer process
export async function initSentry() {
    const dsn = import.meta.env.VITE_SENTRY_DSN;
    if (!dsn) {
        console.log('Sentry DSN not configured, skipping renderer initialization');
        return;
    }

    const version = await getAppVersion();
    const enableSessionReplay = import.meta.env.VITE_ENABLE_SESSION_REPLAY === 'true';

    Sentry.init({
        dsn,
        release: `alma@${version}`,
        environment: import.meta.env.PROD ? 'production' : 'development',
        // Performance monitoring
        tracesSampleRate: 0.1,
        // Session replay observes high-frequency DOM updates. Keep it opt-in so
        // chat streaming, custom carets, and long virtual lists stay responsive.
        replaysSessionSampleRate: enableSessionReplay ? 0.02 : 0,
        replaysOnErrorSampleRate: enableSessionReplay ? 0.2 : 0,
        // Only enabled in production by default
        enabled: import.meta.env.PROD || import.meta.env.VITE_SENTRY_DEBUG === 'true',
        integrations: [
            Sentry.browserTracingIntegration(),
            ...(enableSessionReplay
                ? [
                      Sentry.replayIntegration({
                          maskAllText: true,
                          blockAllMedia: true,
                      }),
                  ]
                : []),
        ],
        beforeSend(event) {
            // Scrub sensitive data
            if (event.request?.headers) {
                delete event.request.headers['Authorization'];
                delete event.request.headers['X-Api-Key'];
            }
            return event;
        },
    });

    console.log('Sentry initialized for renderer process');
}

// Initialize Sentry only (PostHog will be initialized via Provider)
export async function initObservability() {
    await initSentry();
}

// Re-export posthog instance and provider
export { posthog, PHProvider as PostHogProvider };

// Check if PostHog is configured
export function isPostHogConfigured(): boolean {
    return !!import.meta.env.VITE_PUBLIC_POSTHOG_KEY;
}

// Opt out of PostHog capturing (stops all telemetry requests)
export function disableAnalytics() {
    if (isPostHogConfigured()) {
        posthog.opt_out_capturing();
    }
}

// Opt back in to PostHog capturing
export function enableAnalytics() {
    if (isPostHogConfigured()) {
        posthog.opt_in_capturing();
    }
}

// Get PostHog config for provider
export function getPostHogConfig() {
    const enableSessionRecording = import.meta.env.VITE_ENABLE_POSTHOG_SESSION_RECORDING === 'true';
    return {
        apiKey: import.meta.env.VITE_PUBLIC_POSTHOG_KEY || '',
        options: {
            api_host: import.meta.env.VITE_PUBLIC_POSTHOG_HOST || 'https://us.i.posthog.com',
            capture_pageview: false,
            capture_pageleave: false,
            // PostHog's ScrollManager registers a CAPTURE-phase `scroll` listener on
            // window and, for EVERY scroll event from ANY element, reads
            // documentElement.scrollHeight/clientHeight — a forced layout of the
            // whole document per scroll tick (profiled at ~10 ms per event on a long
            // thread while the message list mounted cards). We never send pageview /
            // pageleave, so the scroll properties it collects are dead weight.
            disable_scroll_properties: true,
            // Autocapture (every click / change / submit across the whole app) was
            // the single biggest event-volume driver and is ON by default. We only
            // care about the explicit custom events declared in useAnalytics, so
            // turn it off entirely to cut PostHog billable events.
            autocapture: false,
            // The following are autocapture-style features that PostHog can silently
            // (re-)enable via the remote /flags config, each generating its own
            // high-volume billable events. Pin them OFF client-side so cost can't
            // creep back up from the dashboard side.
            capture_performance: false, // $web_vitals + network performance events
            capture_dead_clicks: false, // $dead_click events
            enable_heatmaps: false, // $$heatmap events
            capture_exceptions: false, // $exception autocapture (Sentry already covers errors)
            disable_session_recording: !enableSessionRecording,
            // We use neither feature flags nor surveys anywhere in the app. Disabling
            // them avoids the separate billable feature-flag/survey requests and the
            // background polling they perform.
            advanced_disable_feature_flags: true,
            disable_surveys: true,
            persistence: 'localStorage' as const,
            loaded: (posthogInstance: typeof posthog) => {
                // Register app version as a super property so it's included in all events
                getAppVersion().then(version => {
                    posthogInstance.register({
                        app_version: version,
                    });
                });
            },
        },
    };
}
