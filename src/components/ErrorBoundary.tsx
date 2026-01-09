import { Component, type ErrorInfo, type ReactNode } from 'react';
import { AlertCircle, RotateCcw } from 'lucide-react';
import { Button } from '@/components/ui/button';

interface ErrorBoundaryProps {
    children: ReactNode;
    /** Optional fallback UI to show when an error occurs */
    fallback?: ReactNode;
    /** Whether to show a minimal inline error instead of a card */
    inline?: boolean;
    /** Callback when an error is caught */
    onError?: (error: Error, errorInfo: ErrorInfo) => void;
    /** Custom error message */
    message?: string;
}

interface ErrorBoundaryState {
    hasError: boolean;
    error: Error | null;
}

/**
 * ErrorBoundary component to catch React rendering errors and prevent white screen crashes.
 *
 * This is particularly useful for components that may have DOM conflicts during
 * streaming updates (e.g., Streamdown rendering while message content changes).
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    constructor(props: ErrorBoundaryProps) {
        super(props);
        this.state = { hasError: false, error: null };
    }

    static getDerivedStateFromError(error: Error): ErrorBoundaryState {
        return { hasError: true, error };
    }

    componentDidCatch(error: Error, errorInfo: ErrorInfo): void {
        console.error('ErrorBoundary caught an error:', error, errorInfo);
        this.props.onError?.(error, errorInfo);
    }

    handleRetry = (): void => {
        this.setState({ hasError: false, error: null });
    };

    render(): ReactNode {
        if (this.state.hasError) {
            if (this.props.fallback) {
                return this.props.fallback;
            }

            if (this.props.inline) {
                return (
                    <span className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
                        <AlertCircle className="size-3.5 text-destructive" />
                        <span>{this.props.message || 'Render error'}</span>
                        <button type="button" onClick={this.handleRetry} className="text-primary hover:underline">
                            Retry
                        </button>
                    </span>
                );
            }

            return (
                <div className="rounded-lg border border-destructive/20 bg-destructive/5 p-4">
                    <div className="flex items-start gap-3">
                        <AlertCircle className="size-5 text-destructive mt-0.5 shrink-0" />
                        <div className="flex-1 min-w-0">
                            <p className="text-sm font-medium text-foreground">{this.props.message || 'Something went wrong while rendering this content'}</p>
                            {this.state.error && <p className="mt-1 text-xs text-muted-foreground font-mono truncate">{this.state.error.message}</p>}
                            <Button variant="outline" size="sm" onClick={this.handleRetry} className="mt-3">
                                <RotateCcw className="size-3.5 mr-1.5" />
                                Try again
                            </Button>
                        </div>
                    </div>
                </div>
            );
        }

        return this.props.children;
    }
}

/**
 * A minimal error boundary specifically for streaming content.
 * Shows a subtle inline error that doesn't disrupt the chat flow.
 */
export class StreamingErrorBoundary extends Component<{ children: ReactNode; onError?: (error: Error) => void }, { hasError: boolean; retryCount: number }> {
    constructor(props: { children: ReactNode; onError?: (error: Error) => void }) {
        super(props);
        this.state = { hasError: false, retryCount: 0 };
    }

    static getDerivedStateFromError(): { hasError: boolean } {
        return { hasError: true };
    }

    componentDidCatch(error: Error, errorInfo: ErrorInfo): void {
        console.error('StreamingErrorBoundary caught an error:', error, errorInfo);
        this.props.onError?.(error);

        // Auto-retry after a short delay (useful for transient streaming conflicts)
        if (this.state.retryCount < 3) {
            setTimeout(() => {
                this.setState(prev => ({
                    hasError: false,
                    retryCount: prev.retryCount + 1,
                }));
            }, 100);
        }
    }

    render(): ReactNode {
        if (this.state.hasError && this.state.retryCount >= 3) {
            return <span className="text-muted-foreground text-sm italic">[Content could not be rendered]</span>;
        }

        return this.props.children;
    }
}
