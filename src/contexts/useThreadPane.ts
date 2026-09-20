import { useContext } from 'react';
import { useParams } from 'react-router-dom';
import { ThreadPaneContext, type ThreadPaneContextValue } from './threadPaneContextDef';

/** The pane this component renders in; null outside any conversation pane. */
export function useThreadPane(): ThreadPaneContextValue | null {
    return useContext(ThreadPaneContext);
}

/**
 * The thread a conversation pane shows: the split pane's own thread, else the
 * routed one. Every place that used to read `useParams().threadId` directly
 * goes through here so the same Chat / ChatLayout code serves both panes.
 */
export function useThreadPaneId(): string | undefined {
    const pane = useContext(ThreadPaneContext);
    const { threadId: routeThreadId } = useParams<{ threadId: string }>();
    return pane?.secondary ? pane.threadId : routeThreadId;
}
