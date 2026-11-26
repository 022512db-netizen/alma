import * as Sentry from './headless/sentry-shim';
import { app } from './headless/electron-shim';

// Initialize Sentry for main process
export function initSentry() {
    // Only initialize in production or when DSN is provided
    const dsn = process.env.SENTRY_DSN;
    if (!dsn) {
        console.log('Sentry DSN not configured, skipping initialization');
        return;
    }

    Sentry.init({
        dsn,
        release: `alma@${app.getVersion()}`,
        environment: app.isPackaged ? 'production' : 'development',
        // Performance monitoring
        tracesSampleRate: 0.1, // Capture 10% of transactions for performance
        // Only send errors in production by default
        enabled: app.isPackaged || process.env.SENTRY_DEBUG === 'true',
        beforeSend(event) {
            // Scrub sensitive data before sending
            if (event.request?.headers) {
                delete event.request.headers['Authorization'];
                delete event.request.headers['X-Api-Key'];
            }
            return event;
        },
    });

    console.log('Sentry initialized for main process');
}

/**
 * Report a non-fatal invariant violation / warning to telemetry. Always logs to the
 * console (visible in dev), and forwards to Sentry when configured (production). Use
 * for "this should never happen" guards that must NOT be silent.
 */
export function captureWarning(message: string, extra?: Record<string, unknown>): void {
    console.error(message, extra ?? '');
    try {
        Sentry.captureMessage(message, { level: 'warning', extra });
    } catch {
        // Sentry not initialized / disabled — console.error above is the fallback.
    }
}

/**
 * Report an operational diagnostic without inheriting console/navigation
 * breadcrumbs that may contain URLs, paths, or user-provided text. Callers are
 * responsible for passing a deliberately narrow numeric/enum payload.
 */
export function captureDiagnosticWarning(message: string, extra: Record<string, unknown>, tags?: Record<string, string>): void {
    console.error(message, extra);
    try {
        Sentry.withScope(scope => {
            scope.clearBreadcrumbs();
            if (tags) scope.setTags(tags);
            Sentry.captureMessage(message, { level: 'warning', extra });
        });
    } catch {
        // Local responsiveness.log remains available when Sentry is disabled.
    }
}

/**
 * Report a fatal-class error (crash guard). Console + Sentry as an error event.
 */
export function captureError(error: unknown, context?: string): void {
    console.error(context ? `${context}:` : 'Error:', error);
    try {
        Sentry.captureException(error instanceof Error ? error : new Error(String(error)), context ? { extra: { context } } : undefined);
    } catch {
        // Sentry not initialized / disabled — console.error above is the fallback.
    }
}
