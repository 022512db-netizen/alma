import React, { useState, useEffect, useCallback } from 'react';
import { useParams } from 'react-router-dom';
import { Layout } from '@/components/Layout';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { BroadcastMessage } from '@/services';
import { useProvidersWithSync } from '@/hooks/useProvidersWithSync';
import { useModelsWithSync, useModelUsage, useSettings } from '@/hooks';

interface ChatLayoutProps {
    children: React.ReactNode;
}

export function ChatLayout({ children }: ChatLayoutProps) {
    const { threadId } = useParams<{ threadId: string }>();
    const { settings } = useSettings();
    const { providers } = useProvidersWithSync();
    const { recordModelUsage } = useModelUsage();
    const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(null);
    const { models } = useModelsWithSync();
    const [selectedModel, setSelectedModel] = useState<string>();
    const [isLoading, setIsLoading] = useState(false);
    const [showBottomShadow, setShowBottomShadow] = useState(false);

    const applyThreadUpdate = useCallback((mutator: (thread: ChatThreadWithMessages) => ChatThreadWithMessages) => {
        setCurrentThread(prevThread => {
            if (!prevThread) return prevThread;
            const nextThread = mutator(prevThread);
            return nextThread === prevThread ? prevThread : nextThread;
        });
    }, []);

    useEffect(() => {
        if (settings?.chat?.defaultModel) {
            setSelectedModel(settings.chat.defaultModel);
        }
    }, [settings?.chat?.defaultModel]);

    const loadModels = useCallback(() => {
        try {
            // Set default model if none selected and no thread-specific model
            if (models.length > 0 && !selectedModel && !currentThread?.model) {
                setSelectedModel(`${models[0].providerId}:${models[0].id}`);
            }
        } catch (error) {
            console.error('Failed to load models:', error);
        }
    }, [currentThread?.model, models, selectedModel]);

    // Reload models when providers change
    useEffect(() => {
        loadModels();
    }, [providers, loadModels]);

    useEffect(() => {
        if (threadId) {
            chatThreadManager.getThread(threadId).then(thread => {
                if (thread) {
                    setCurrentThread(thread);
                    if (thread.model) {
                        setSelectedModel(thread.model);
                    }
                } else {
                    console.warn('Thread not found:', threadId);
                    setCurrentThread(null);
                }
            });
        } else {
            setCurrentThread(null);
        }
    }, [threadId]);

    useEffect(() => {
        if (!threadId) return;

        const unsubscribeThreads = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'message_deleted') {
                const data = message.data as { id: string; threadId?: string };
                if (!data.threadId || data.threadId !== threadId) return;
                setCurrentThread(prev => {
                    if (!prev) return prev;
                    return { ...prev, messages: prev.messages.filter(m => m.id !== data.id) };
                });
                return;
            }

            const shouldRefetch = message.type === 'thread_updated' || message.type === 'message_added';
            if (shouldRefetch) {
                let tid: string | undefined;
                if (message.type === 'thread_updated') {
                    tid = (message.data as ChatThread).id;
                } else if (message.data && typeof message.data === 'object' && 'threadId' in message.data) {
                    tid = (message.data as { threadId?: string }).threadId;
                }
                if (!tid || tid !== threadId) return;
                chatThreadManager.getThread(threadId).then(thread => {
                    if (thread) setCurrentThread(thread);
                });
                return;
            }

            if (message.type === 'message_streaming' || message.type === 'message_updated') {
                const messageData = message.data as ChatMessage;
                if (messageData.threadId !== threadId) return;
                setCurrentThread(prevThread => {
                    if (prevThread) {
                        const updated = { ...prevThread };
                        const idx = updated.messages.findIndex(m => m.id === messageData.id);
                        if (idx !== -1) updated.messages[idx] = messageData;
                        return updated;
                    }
                    return prevThread;
                });
            }
        });

        return () => {
            unsubscribeThreads();
        };
    }, [threadId]);

    const handleModelChange = (modelId: string) => {
        if (modelId) {
            setSelectedModel(modelId);
            // Record model usage when user selects it
            recordModelUsage(modelId);
        }
    };

    const handleSetIsLoading = (loading: boolean) => {
        setIsLoading(loading);
    };

    const handleShowShadowChange = useCallback((showShadow: boolean) => {
        setShowBottomShadow(showShadow);
    }, []);

    const chatThreadInfo = currentThread
        ? {
              title: currentThread.title,
              messageCount: currentThread.messages.length,
              selectedModel,
              models,
              isLoading,
              onModelChange: handleModelChange,
              onRefreshModels: loadModels,
          }
        : undefined;

    return (
        <Layout chatThreadInfo={chatThreadInfo} showBottomShadow={showBottomShadow}>
            {React.isValidElement(children)
                ? React.cloneElement(children, {
                      currentThread,
                      models,
                      selectedModel,
                      setSelectedModel: handleModelChange,
                      isLoading,
                      setIsLoading: handleSetIsLoading,
                      loadModels,
                      onShowShadowChange: handleShowShadowChange,
                      updateThread: applyThreadUpdate,
                  })
                : children}
        </Layout>
    );
}
