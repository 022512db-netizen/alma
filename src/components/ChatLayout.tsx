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
            const shouldRefetch = message.type === 'thread_updated' || message.type === 'message_added' || message.type === 'message_deleted';
            if (shouldRefetch) {
                const tid = message.type === 'thread_updated' ? (message.data as ChatThread).id : (message.data as ChatMessage).threadId;
                if (tid !== threadId) return;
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
                  })
                : children}
        </Layout>
    );
}
