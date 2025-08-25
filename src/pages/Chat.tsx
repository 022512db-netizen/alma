import { useState, useEffect, useRef, useLayoutEffect, useCallback } from 'react';
import { useParams } from 'react-router-dom';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread } from '@/lib/newChatThreads';
import { BroadcastMessage } from '@/services';
import { useI18n } from '@/hooks';
import { ChatMessageCard } from '@/components/ChatMessageCard';
import { XIcon } from 'lucide-react';
import {
    PromptInput,
    PromptInputImageUpload,
    PromptInputModelSelect,
    PromptInputModelSelectContent,
    PromptInputModelSelectItem,
    PromptInputModelSelectTrigger,
    PromptInputModelSelectValue,
    PromptInputSubmit,
    PromptInputTextarea,
    PromptInputToolbar,
    PromptInputTools,
} from '@/components/ai-elements/prompt-input';
import { ModelWithProvider } from '@/services';
import { FileUIPart, TextUIPart } from 'ai';

// Per-thread state storage
const threadStates = new Map<
    string,
    {
        input: string;
        isLoading: boolean;
        attachedImages: Array<{ file: File; dataUrl: string }>;
    }
>();

interface ChatProps {
    currentThread?: ChatThreadWithMessages | null;
    models?: Array<ModelWithProvider>;
    selectedModel?: string;
    setSelectedModel?: (model: string) => void;
    isLoading?: boolean;
    setIsLoading?: (loading: boolean) => void;
    loadModels?: () => void;
    onScrollChange?: (showShadow: boolean) => void;
}

export function Chat({ models, setSelectedModel, currentThread, selectedModel = '', setIsLoading = () => {}, onScrollChange }: ChatProps) {
    const { t } = useI18n();
    const { threadId } = useParams<{ threadId: string }>();
    const [input, setInput] = useState('');
    const [localIsLoading, setLocalIsLoading] = useState(false);
    const [attachedImages, setAttachedImages] = useState<Array<{ file: File; dataUrl: string }>>([]);
    const messagesEndRef = useRef<HTMLDivElement>(null);
    const textAreaRef = useRef<HTMLTextAreaElement>(null);
    const messagesContainerRef = useRef<HTMLDivElement>(null);

    // Get or initialize thread state
    const getThreadState = useCallback((id: string) => {
        if (!threadStates.has(id)) {
            threadStates.set(id, {
                input: '',
                isLoading: false,
                attachedImages: [],
            });
        }
        return threadStates.get(id)!;
    }, []);

    // Save thread state
    const saveThreadState = useCallback(
        (id: string, state: Partial<{ input: string; isLoading: boolean; attachedImages: Array<{ file: File; dataUrl: string }> }>) => {
            const currentState = getThreadState(id);
            threadStates.set(id, { ...currentState, ...state });
        },
        [getThreadState]
    );

    // Load thread state when threadId changes
    useEffect(() => {
        if (threadId) {
            const state = getThreadState(threadId);
            setInput(state.input);
            setLocalIsLoading(state.isLoading);
            setAttachedImages(state.attachedImages);
        } else {
            setInput('');
            setLocalIsLoading(false);
            setAttachedImages([]);
        }
    }, [threadId, getThreadState]);

    // Focus input when component mounts
    useEffect(() => {
        if (textAreaRef.current) {
            textAreaRef.current.focus();
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [textAreaRef.current]);

    useEffect(() => {
        if (textAreaRef.current) {
            textAreaRef.current.focus();
        }
    }, [threadId]);

    // Handle input changes and save to thread state
    const handleInputChange = useCallback(
        (value: string) => {
            setInput(value);
            if (threadId) {
                saveThreadState(threadId, { input: value });
            }
        },
        [threadId, saveThreadState]
    );

    // Handle image upload
    const handleImageSelect = useCallback(
        (file: File, dataUrl: string) => {
            const newImages = [...attachedImages, { file, dataUrl }];
            setAttachedImages(newImages);
            if (threadId) {
                saveThreadState(threadId, { attachedImages: newImages });
            }
        },
        [attachedImages, threadId, saveThreadState]
    );

    // Handle image removal
    const handleRemoveImage = useCallback(
        (index: number) => {
            const newImages = attachedImages.filter((_, i) => i !== index);
            setAttachedImages(newImages);
            if (threadId) {
                saveThreadState(threadId, { attachedImages: newImages });
            }
        },
        [attachedImages, threadId, saveThreadState]
    );

    // Handle loading state changes and save to thread state
    const handleIsLoadingChange = useCallback(
        (loading: boolean) => {
            setLocalIsLoading(loading);
            setIsLoading(loading);
            if (threadId) {
                saveThreadState(threadId, { isLoading: loading });
            }
        },
        [threadId, setIsLoading, saveThreadState]
    );

    let lastMessageContentLength = 0;
    if (currentThread?.messages?.length) {
        const lastMessage = currentThread.messages[currentThread.messages.length - 1].message;
        const textPart = lastMessage.parts?.find(part => part.type === 'text');
        lastMessageContentLength = textPart && textPart.type === 'text' ? (textPart.text || '').length : 0;
    }

    useLayoutEffect(() => {
        scrollToBottom();
    }, [lastMessageContentLength]);

    // Listen to message container scroll
    useEffect(() => {
        const messagesContainer = messagesContainerRef.current;
        if (!messagesContainer || !onScrollChange) return;

        const handleScroll = () => {
            const scrollTop = messagesContainer.scrollTop;
            const shouldShowShadow = scrollTop > 10;
            onScrollChange(shouldShowShadow);
        };

        messagesContainer.addEventListener('scroll', handleScroll, { passive: true });
        return () => messagesContainer.removeEventListener('scroll', handleScroll);
    }, [onScrollChange]);

    useEffect(() => {
        if (!threadId) return;

        const unsubscribeThreads = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'thread_generating') {
                const threadData = message.data as ChatThread;
                if (threadData.id !== threadId) return;
                handleIsLoadingChange(threadData.isGenerating);
            } else if (message.type === 'generation_error') {
                const errorData = message.data as { error: string };
                console.error('Generation error:', errorData.error);
            }
        });

        return () => {
            unsubscribeThreads();
        };
    }, [threadId, handleIsLoadingChange]);

    const scrollToBottom = () => {
        messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    };

    const sendMessage = async () => {
        if (!currentThread) return;

        // If currently generating, stop generation first
        if (localIsLoading) {
            try {
                await chatThreadManager.stopGeneration(currentThread.id);
                // Wait a short time to ensure stop completes
                await new Promise(resolve => setTimeout(resolve, 100));
                return;
            } catch (error) {
                console.error('Failed to stop generation:', error);
            }
        }

        if ((!input.trim() && attachedImages.length === 0) || !selectedModel) return;

        // Create content parts for text and images
        const contentParts: Array<TextUIPart | FileUIPart> = [];

        if (input.trim()) {
            contentParts.push({
                type: 'text',
                text: input.trim(),
            });
        }

        // Add image parts
        for (const image of attachedImages) {
            contentParts.push({
                type: 'file',
                mediaType: 'image',
                url: image.dataUrl,
            });
        }

        const userMessage = {
            role: 'user' as const,
            parts: contentParts,
        };

        handleInputChange('');
        setAttachedImages([]);
        if (threadId) {
            saveThreadState(threadId, { attachedImages: [] });
        }
        handleIsLoadingChange(true);

        // Keep input focused
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 0);

        try {
            // Add user message
            await chatThreadManager.addMessage(currentThread.id, userMessage);

            // Get updated thread messages
            const updatedThread = await chatThreadManager.getThread(currentThread.id);
            if (!updatedThread) return;

            // Generate response via WebSocket
            await chatThreadManager.generateResponse(
                currentThread.id,
                selectedModel,
                updatedThread.messages.map(msg => msg.message)
            );
        } catch (error) {
            console.error('Chat error:', error);
            handleIsLoadingChange(false);
        }

        // Ensure input is refocused after completion
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 100);
    };

    if (!threadId) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center text-gray-500">
                    <p className="text-lg mb-2">{t('app.name')}</p>
                    <p className="text-sm">{t('chat.newChat')}</p>
                </div>
            </div>
        );
    }

    if (!currentThread) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center text-gray-500">
                    <p>{t('common.loading')}</p>
                </div>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full p-4 pt-0">
            <div ref={messagesContainerRef} className="flex-1 overflow-y-auto mb-4 space-y-4">
                {currentThread.messages.map(message => (
                    <ChatMessageCard key={message.id} currentThread={currentThread} message={message} isLoading={localIsLoading} />
                ))}
                <div ref={messagesEndRef} />
            </div>

            <div className="relative w-full">
                {/* Image previews */}
                {attachedImages.length > 0 && (
                    <div className="mb-4 flex flex-wrap gap-2">
                        {attachedImages.map((image, index) => (
                            <div key={index} className="relative">
                                <img src={image.dataUrl} alt={`Upload ${index + 1}`} className="w-24 h-24 object-cover rounded-lg border" />
                                <button
                                    onClick={() => handleRemoveImage(index)}
                                    className="absolute -top-2 -right-2 bg-red-500 text-white rounded-full w-6 h-6 flex items-center justify-center hover:bg-red-600"
                                >
                                    <XIcon className="w-4 h-4" />
                                </button>
                            </div>
                        ))}
                    </div>
                )}

                <PromptInput
                    onSubmit={e => {
                        e.preventDefault();
                        sendMessage();
                    }}
                    className="mt-4 relative bg-transparent"
                >
                    <PromptInputTextarea
                        ref={textAreaRef}
                        value={input}
                        onChange={e => handleInputChange(e.target.value)}
                        placeholder={t('chat.typing')}
                        disabled={!selectedModel}
                    />
                    <PromptInputToolbar>
                        <PromptInputTools>
                            <PromptInputImageUpload onImageSelect={handleImageSelect} disabled={!selectedModel || localIsLoading} />
                            <PromptInputModelSelect
                                onValueChange={value => {
                                    setSelectedModel?.(value);
                                }}
                                value={selectedModel}
                            >
                                <PromptInputModelSelectTrigger>
                                    <PromptInputModelSelectValue />
                                </PromptInputModelSelectTrigger>
                                <PromptInputModelSelectContent>
                                    {models?.map(model => (
                                        <PromptInputModelSelectItem key={`${model.providerId}:${model.id}`} value={`${model.providerId}:${model.id}`}>
                                            {model.providerName} - {model.name}
                                        </PromptInputModelSelectItem>
                                    ))}
                                </PromptInputModelSelectContent>
                            </PromptInputModelSelect>
                        </PromptInputTools>
                        <PromptInputSubmit className="absolute right-1 bottom-1" status={localIsLoading ? 'streaming' : 'ready'} />
                    </PromptInputToolbar>
                </PromptInput>
            </div>
        </div>
    );
}
