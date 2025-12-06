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

    Sentry.init({
        dsn,
        release: `alma@${version}`,
        environment: import.meta.env.PROD ? 'production' : 'development',
        // Performance monitoring
        tracesSampleRate: 0.1,
        // Replay for session recording (optional, can be removed if not needed)
        replaysSessionSampleRate: 0.1,
        replaysOnErrorSampleRate: 1.0,
        // Only enabled in production by default
        enabled: import.meta.env.PROD || import.meta.env.VITE_SENTRY_DEBUG === 'true',
        integrations: [
            Sentry.browserTracingIntegration(),
            Sentry.replayIntegration({
                maskAllText: true,
                blockAllMedia: true,
            }),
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

// Generate or retrieve a persistent anonymous user ID
function getOrCreateDistinctId(): string {
    const storageKey = 'alma_distinct_id';
    let distinctId = localStorage.getItem(storageKey);

    if (!distinctId) {
        distinctId = `anon_${crypto.randomUUID()}`;
        localStorage.setItem(storageKey, distinctId);
    }

    return distinctId;
}

// Initialize PostHog for analytics
export async function initPostHog() {
    const apiKey = import.meta.env.VITE_PUBLIC_POSTHOG_KEY;
    const apiHost = import.meta.env.VITE_PUBLIC_POSTHOG_HOST || 'https://us.i.posthog.com';

    if (!apiKey) {
        console.log('PostHog API key not configured, skipping initialization');
        return;
    }

    const version = await getAppVersion();

    posthog.init(apiKey, {
        api_host: apiHost,
        // Disable automatic pageview tracking (we'll handle it with React Router)
        capture_pageview: false,
        // Disable automatic page leave tracking
        capture_pageleave: false,
        // Enable session recording
        disable_session_recording: false,
        // Persistence
        persistence: 'localStorage',
        // Bootstrap properties
        bootstrap: {
            distinctID: getOrCreateDistinctId(),
        },
        loaded: ph => {
            // Set app version as a super property
            ph.register({
                app_version: version,
                platform: navigator.platform,
                electron: true,
            });
            console.log('PostHog initialized');
        },
    });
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

// Get PostHog config for provider
export function getPostHogConfig() {
    return {
        apiKey: import.meta.env.VITE_PUBLIC_POSTHOG_KEY || '',
        options: {
            api_host: import.meta.env.VITE_PUBLIC_POSTHOG_HOST || 'https://us.i.posthog.com',
            capture_pageview: false,
            capture_pageleave: false,
            disable_session_recording: false,
            persistence: 'localStorage' as const,
        },
    };
}

// Utility functions for tracking

/**
 * Track a custom event
 */
export function trackEvent(eventName: string, properties?: Record<string, unknown>) {
    posthog.capture(eventName, properties);
}

/**
 * Track page/screen view
 */
export function trackPageView(pageName: string, properties?: Record<string, unknown>) {
    posthog.capture('$pageview', {
        $current_url: pageName,
        ...properties,
    });
}

/**
 * Identify user (if you have user accounts)
 */
export function identifyUser(userId: string, properties?: Record<string, unknown>) {
    posthog.identify(userId, properties);
}

/**
 * Reset user identity (on logout)
 */
export function resetUser() {
    posthog.reset();
}
