import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import { newChatThreadManager as chatThreadManager, ChatThread } from '@/lib/newChatThreads';
import { BroadcastMessage, ChatMessage } from '@/services';
import { useI18n } from './useI18n';

export interface UseThreadsReturn {
    threads: ChatThread[];
    highlightedThread: string | null;
    deleteThread: (threadId: string, isActive?: boolean) => void;
    isLoading: boolean;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    error: any;
    mutate: () => void;
}

const fetchThreads = async (): Promise<ChatThread[]> => {
    return chatThreadManager.getThreads();
};

export function useThreads(): UseThreadsReturn {
    const { t } = useI18n();
    const navigate = useNavigate();
    const [highlightedThread, setHighlightedThread] = useState<string | null>(null);

    const { data: threads = [], isLoading, error, mutate } = useSWR('threads', fetchThreads);

    useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (
                message.type === 'thread_created' ||
                message.type === 'thread_updated' ||
                message.type === 'thread_deleted' ||
                message.type === 'thread_generating'
            ) {
                mutate();
            }

            if (message.type === 'thread_focus' && (message.data as ChatMessage).threadId) {
                const threadId = (message.data as ChatMessage).threadId;
                setHighlightedThread(threadId);

                setTimeout(() => {
                    setHighlightedThread(null);
                }, 1000);
            }
        });

        return unsubscribe;
    }, [mutate]);

    const deleteThread = useCallback(
        (threadId: string, isActive = false) => {
            if (confirm(t('chat.clearHistory'))) {
                chatThreadManager.deleteThread(threadId);
                if (isActive) {
                    navigate('/');
                }
            }
        },
        [t, navigate]
    );

    return {
        threads,
        highlightedThread,
        deleteThread,
        isLoading,
        error,
        mutate,
    };
}
