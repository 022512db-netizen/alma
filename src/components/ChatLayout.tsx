import React, { useState, useEffect } from 'react';
import { useParams } from 'react-router-dom';
import { Layout } from '@/components/Layout';
import { apiClient, ModelWithProvider } from '@/services';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { BroadcastMessage } from '@/services';
import { useSettings } from '@/components/SettingsProvider';
import { useProviderContext } from '@/components/ProviderProvider';
import { useModelUsage } from '@/hooks';

interface ChatLayoutProps {
    children: React.ReactNode;
}

export function ChatLayout({ children }: ChatLayoutProps) {
    const { threadId } = useParams<{ threadId: string }>();
    const { settings } = useSettings();
    const { providers } = useProviderContext();
    const { sortModelsByUsage, getMostRecentModel, recordModelUsage } = useModelUsage();
    const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(null);
    const [models, setModels] = useState<Array<ModelWithProvider>>([]);
    const [selectedModel, setSelectedModel] = useState<string>();
    const [isLoading, setIsLoading] = useState(false);
    const [showBottomShadow, setShowBottomShadow] = useState(false);

    useEffect(() => {
        if (settings?.chat?.defaultModel) {
            setSelectedModel(settings.chat.defaultModel);
        }
    }, [settings?.chat?.defaultModel]);

    const loadModels = React.useCallback(async () => {
        try {
            const response = await apiClient.getModels();
            const sortedModels = await sortModelsByUsage(response.data);
            setModels(sortedModels);

            // Set default model if none selected and no thread-specific model
            if (sortedModels.length > 0 && !selectedModel && !currentThread?.model) {
                const mostRecent = await getMostRecentModel(sortedModels);
                if (mostRecent) {
                    setSelectedModel(mostRecent);
                } else {
                    // If no usage history, use the first model
                    setSelectedModel(`${sortedModels[0].providerId}:${sortedModels[0].id}`);
                }
            }
        } catch (error) {
            console.error('Failed to load models:', error);
        }
    }, [selectedModel, currentThread?.model, sortModelsByUsage, getMostRecentModel]);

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
            if (message.type === 'thread_updated') {
                const threadData = message.data as ChatThread;
                if (threadData.id !== threadId) return;
                setCurrentThread(prevThread => {
                    if (prevThread) {
                        return {
                            ...prevThread,
                            ...threadData,
                        };
                    }
                    return prevThread;
                });
            } else if (message.type === 'message_added' || message.type === 'message_updated' || message.type === 'message_streaming') {
                const messageData = message.data as ChatMessage;
                if (messageData.threadId !== threadId) return;

                setCurrentThread(prevThread => {
                    if (prevThread) {
                        const updatedThread = { ...prevThread };
                        if (message.type === 'message_streaming') {
                            const index = updatedThread.messages.findIndex(m => m.id === messageData.id);
                            if (index !== -1) {
                                updatedThread.messages[index] = messageData;
                            }
                        } else {
                            const index = updatedThread.messages.findIndex(m => m.id === messageData.id);
                            if (index !== -1) {
                                updatedThread.messages[index] = messageData;
                            } else {
                                updatedThread.messages.push(messageData);
                            }
                        }
                        return updatedThread;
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

    const handleScrollChange = (showShadow: boolean) => {
        setShowBottomShadow(showShadow);
    };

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
                      onScrollChange: handleScrollChange,
                  })
                : children}
        </Layout>
    );
}
