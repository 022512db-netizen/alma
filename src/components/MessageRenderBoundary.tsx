import { Component, type ErrorInfo, type ReactNode } from 'react';
import { AlertCircle, RotateCcw } from 'lucide-react';
import { useI18n } from '@/hooks/useI18n';
import type { ChatMessage } from '@/types/chat';

interface BoundaryProps {
    message: ChatMessage;
    title: string;
    retryLabel: string;
    children: ReactNode;
}

interface BoundaryState {
    error: Error | null;
}

/**
 * Contains a render or commit failure to the one message that caused it. Without it, an
 * error anywhere in a message card (e.g. React's `insertBefore` NotFoundError while
 * committing a markdown subtree) unmounted the whole app root: the window went blank,
 * RepaintGuard reloaded it, and the thread re-mounted the same message and failed again.
 */
class MessageRenderBoundaryInner extends Component<BoundaryProps, BoundaryState> {
    state: BoundaryState = { error: null };

    static getDerivedStateFromError(error: Error): BoundaryState {
        return { error };
    }

    componentDidCatch(error: Error, errorInfo: ErrorInfo): void {
        // The component stack names the subtree that failed; the bare error stack stops inside React.
        console.error(`[MessageRenderBoundary] message ${this.props.message.id} failed to render:`, error, errorInfo.componentStack);
    }

    render(): ReactNode {
        if (!this.state.error) return this.props.children;
        const text = (this.props.message.message.parts || [])
            .map(part => (part.type === 'text' ? part.text : ''))
            .filter(Boolean)
            .join('\n\n');
        return (
            <div className="rounded-lg border border-destructive/20 bg-destructive/5 p-3 text-sm">
                <div className="flex items-center gap-2 text-muted-foreground">
                    <AlertCircle className="size-4 shrink-0 text-destructive" />
                    <span className="flex-1 truncate text-left">
                        {this.props.title} <span className="font-mono text-xs">{this.state.error.message}</span>
                    </span>
                    <button
                        type="button"
                        onClick={() => this.setState({ error: null })}
                        className="inline-flex items-center gap-1 text-primary hover:underline"
                    >
                        <RotateCcw className="size-3.5" />
                        {this.props.retryLabel}
                    </button>
                </div>
                {text && <div className="mt-2 max-h-96 overflow-auto whitespace-pre-wrap break-words text-left text-foreground">{text}</div>}
            </div>
        );
    }
}

/** Per-message error boundary; the fallback shows the message's raw text so nothing is lost. */
export function MessageRenderBoundary({ message, children }: { message: ChatMessage; children: ReactNode }) {
    const { t } = useI18n();
    return (
        <MessageRenderBoundaryInner key={message.id} message={message} title={t('chat.renderFailed.title')} retryLabel={t('chat.renderFailed.retry')}>
            {children}
        </MessageRenderBoundaryInner>
    );
}
