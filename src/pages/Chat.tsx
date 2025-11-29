import { useState, useEffect, useRef, useCallback } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { BroadcastMessage } from '@/services';
import { useI18n } from '@/hooks';
import { ChatMessageCard } from '@/components/ChatMessageCard';
import { TypingIndicator } from '@/components/TypingIndicator';
import { ArrowDown, Wrench, XIcon } from 'lucide-react';
import {
    PromptInput,
    PromptInputFileUpload,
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
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { filePartsToAttachments, type AttachmentDraft } from '@/lib/attachmentUtils';

const BUILT_IN_TOOL_HINTS = [
    {
        name: 'read_file',
        description: 'Inspect files with optional line ranges for context.',
        example: 'src/App.tsx',
    },
    {
        name: 'write_file',
        description: 'Create or overwrite files with new text.',
        example: 'docs/notes.md',
    },
    {
        name: 'edit_file',
        description: 'Replace snippets without rewriting the whole file.',
        example: 'update import',
    },
    {
        name: 'ls',
        description: 'Review directory contents to plan work.',
        example: 'src/components',
    },
    {
        name: 'bash',
        description: 'Run project commands like tests or linters.',
        example: 'pnpm lint',
    },
    {
        name: 'search',
        description: 'Locate keywords quickly via ripgrep.',
        example: 'AuthProvider',
    },
    {
        name: 'web_search',
        description: 'Look things up with DuckDuckGo.',
        example: 'React Suspense guide',
    },
    {
        name: 'fetch',
        description: 'Pull raw text from remote URLs.',
        example: 'https://api...',
    },
] as const;

// Per-thread state storage
const threadStates = new Map<
    string,
    {
        input: string;
        isLoading: boolean;
        attachedFiles: AttachmentDraft[];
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
    onShowShadowChange?: (showShadow: boolean) => void;
    updateThread?: (updater: (thread: ChatThreadWithMessages) => ChatThreadWithMessages) => void;
    deletingMessageIds?: Set<string>;
}

export function Chat({
    models,
    setSelectedModel,
    currentThread,
    selectedModel = '',
    setIsLoading = () => {},
    onShowShadowChange,
    updateThread,
    deletingMessageIds,
}: ChatProps) {
    const { t } = useI18n();
    const { threadId } = useParams<{ threadId: string }>();
    const navigate = useNavigate();
    const [input, setInput] = useState('');
    const [localIsLoading, setLocalIsLoading] = useState(false);
    const [attachedFiles, setAttachedFiles] = useState<AttachmentDraft[]>([]);
    const [editingTargetId, setEditingTargetId] = useState<string | null>(null);
    const [inputHeight, setInputHeight] = useState(0);
    const messagesEndRef = useRef<HTMLDivElement>(null);
    const messagesContentRef = useRef<HTMLDivElement>(null);
    const textAreaRef = useRef<HTMLTextAreaElement>(null);
    const messagesContainerRef = useRef<HTMLDivElement>(null);
    const inputContainerRef = useRef<HTMLDivElement>(null);
    const [followBottom, setFollowBottom] = useState(true);

    useEffect(() => {
        const messagesContainer = messagesContainerRef.current;
        if (!messagesContainer) return;
        const isNearBottom = messagesContainer.scrollHeight - messagesContainer.scrollTop - messagesContainer.clientHeight <= 80;
        setFollowBottom(isNearBottom);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [currentThread?.id, messagesContainerRef.current]);

    // Get or initialize thread state
    const getThreadState = useCallback((id: string) => {
        if (!threadStates.has(id)) {
            threadStates.set(id, {
                input: '',
                isLoading: false,
                attachedFiles: [],
            });
        }
        return threadStates.get(id)!;
    }, []);

    // Save thread state
    const saveThreadState = useCallback(
        (id: string, state: Partial<{ input: string; isLoading: boolean; attachedFiles: AttachmentDraft[] }>) => {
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
            setAttachedFiles(state.attachedFiles);
        } else {
            setInput('');
            setLocalIsLoading(false);
            setAttachedFiles([]);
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

    const handleBranchRequest = useCallback(
        async (messageId: string) => {
            if (!currentThread) return;
            try {
                const newThread = await chatThreadManager.branchThreadFromMessage(currentThread, messageId);
                if (newThread) {
                    navigate(`/chat/${newThread.id}`);
                }
            } catch (error) {
                console.error('Failed to create branch:', error);
            }
        },
        [currentThread, navigate]
    );

    // Handle file upload
    const handleFileSelect = useCallback(
        (file: File, dataUrl?: string, mediaType?: string) => {
            const actualMediaType = mediaType || file.type || 'application/octet-stream';
            const newFiles = [...attachedFiles, { file, dataUrl, mediaType: actualMediaType }];
            setAttachedFiles(newFiles);
            if (threadId) {
                saveThreadState(threadId, { attachedFiles: newFiles });
            }
        },
        [attachedFiles, threadId, saveThreadState]
    );

    // Handle file removal
    const handleRemoveFile = useCallback(
        (index: number) => {
            const newFiles = attachedFiles.filter((_, i) => i !== index);
            setAttachedFiles(newFiles);
            if (threadId) {
                saveThreadState(threadId, { attachedFiles: newFiles });
            }
        },
        [attachedFiles, threadId, saveThreadState]
    );

    const handleInsertToolReference = useCallback(
        (toolName: string) => {
            const addition = input.length > 0 ? `\n\n#tool ${toolName}: ` : `#tool ${toolName}: `;
            const nextValue = `${input}${addition}`;
            handleInputChange(nextValue);
            setTimeout(() => {
                const textarea = textAreaRef.current;
                if (textarea) {
                    textarea.focus();
                    const len = textarea.value.length;
                    textarea.setSelectionRange(len, len);
                }
            }, 0);
        },
        [handleInputChange, input]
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

    useEffect(() => {
        const inputContainer = inputContainerRef.current;
        if (!inputContainer) return;

        const height = inputContainer.getBoundingClientRect().height;
        setInputHeight(height);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [inputContainerRef.current]);

    // Monitor input container height
    useEffect(() => {
        const inputContainer = inputContainerRef.current;
        if (!inputContainer) return;

        const resizeObserver = new ResizeObserver(entries => {
            for (const entry of entries) {
                setInputHeight(entry.contentRect.height);
            }
        });

        resizeObserver.observe(inputContainer);
        return () => resizeObserver.disconnect();
    }, []);

    // Listen to message container scroll
    useEffect(() => {
        const messagesContainer = messagesContainerRef.current;
        if (!messagesContainer) return;

        const handleScroll = () => {
            // Auto-follow only when user is near the bottom
            const isNearBottom = messagesContainer.scrollHeight - messagesContainer.scrollTop - messagesContainer.clientHeight <= 80;
            setFollowBottom(isNearBottom);
            const shouldShowShadow = messagesContainer.scrollTop > 10;
            onShowShadowChange?.(shouldShowShadow);
        };

        messagesContainer.addEventListener('scroll', handleScroll, { passive: true });
        return () => messagesContainer.removeEventListener('scroll', handleScroll);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [onShowShadowChange, messagesContainerRef.current]);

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

    // Monitor messages container height changes (for Markdown rendering completion)
    // Observe content height changes (e.g., streaming tokens, images loading)
    useEffect(() => {
        const contentEl = messagesContentRef.current;
        if (!contentEl) return;

        const resizeObserver = new ResizeObserver(() => {
            if (followBottom) {
                scrollToBottom();
            }
        });

        resizeObserver.observe(contentEl);
        return () => resizeObserver.disconnect();
    }, [followBottom]);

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

        if ((!input.trim() && attachedFiles.length === 0) || !selectedModel) return;

        // Create content parts for text and images
        const contentParts: Array<TextUIPart | FileUIPart> = [];

        if (input.trim()) {
            contentParts.push({
                type: 'text',
                text: input.trim(),
            });
        }

        // Add file parts as FileUIPart (do not flatten)
        for (const attachment of attachedFiles) {
            if (!attachment.dataUrl) continue;
            const mt = attachment.mediaType || 'application/octet-stream';
            const filePart: FileUIPart = {
                type: 'file',
                mediaType: mt === 'application/json' || mt.startsWith('text/') ? 'text/plain' : mt,
                url: attachment.dataUrl,
                filename: attachment.file.name,
            };
            contentParts.push(filePart);
        }

        const userMessage = {
            role: 'user' as const,
            parts: contentParts,
        };

        handleInputChange('');
        setAttachedFiles([]);
        if (threadId) {
            saveThreadState(threadId, { attachedFiles: [] });
        }
        handleIsLoadingChange(true);

        // Keep input focused
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 0);

        // Optimistically reflect the outgoing message in the UI
        const wasEditing = Boolean(editingTargetId);
        const editingTargetIdSnapshot = editingTargetId;
        const optimisticMessageId = editingTargetIdSnapshot ?? `optimistic-${Date.now()}`;
        const optimisticTimestamp = new Date().toISOString();
        const activeThreadId = currentThread.id;
        let rollbackMessage: ChatMessage | undefined;

        if (updateThread) {
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                if (wasEditing && editingTargetIdSnapshot) {
                    const idx = thread.messages.findIndex(m => m.id === editingTargetIdSnapshot);
                    if (idx === -1) return thread;
                    const targetMessage = thread.messages[idx];
                    rollbackMessage = targetMessage;
                    const updatedMessages = [...thread.messages];
                    updatedMessages[idx] = {
                        ...targetMessage,
                        message: {
                            ...targetMessage.message,
                            role: userMessage.role,
                            parts: userMessage.parts,
                        },
                        timestamp: optimisticTimestamp,
                        updatedAt: optimisticTimestamp,
                    };
                    return { ...thread, messages: updatedMessages };
                }

                if (!wasEditing) {
                    const lastMetadata = thread.messages.length > 0 ? (thread.messages[thread.messages.length - 1].metadata ?? {}) : {};
                    const optimisticUiMessage: ChatMessage['message'] = {
                        id: optimisticMessageId,
                        role: userMessage.role,
                        parts: userMessage.parts,
                    };
                    const optimisticMessage: ChatMessage = {
                        id: optimisticMessageId,
                        threadId: thread.id,
                        message: optimisticUiMessage,
                        timestamp: optimisticTimestamp,
                        createdAt: optimisticTimestamp,
                        updatedAt: optimisticTimestamp,
                        metadata: {
                            ...lastMetadata,
                            depth: thread.messages.length,
                            slotId: optimisticMessageId,
                            versionIndex: 0,
                            versionCount: 1,
                        },
                    };
                    return { ...thread, messages: [...thread.messages, optimisticMessage] };
                }

                return thread;
            });
        }

        const rollbackOptimistic = () => {
            if (!updateThread) return;
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                if (wasEditing && editingTargetIdSnapshot && rollbackMessage) {
                    const idx = thread.messages.findIndex(m => m.id === editingTargetIdSnapshot);
                    if (idx === -1) return thread;
                    const restoredMessages = [...thread.messages];
                    restoredMessages[idx] = rollbackMessage;
                    return { ...thread, messages: restoredMessages };
                }
                if (!wasEditing) {
                    const remaining = thread.messages.filter(m => m.id !== optimisticMessageId);
                    if (remaining.length === thread.messages.length) return thread;
                    return { ...thread, messages: remaining };
                }
                return thread;
            });
        };

        let shouldRollbackOptimistic = true;

        try {
            // Ensure we follow bottom when sending and streaming
            setFollowBottom(true);

            const createdMessage = await chatThreadManager.addMessage(currentThread.id, userMessage, {
                replaceMessageId: editingTargetIdSnapshot ?? undefined,
            });

            if (!createdMessage) {
                throw new Error('Failed to add message');
            }

            setEditingTargetId(null);

            if (updateThread) {
                updateThread(thread => {
                    if (thread.id !== activeThreadId) return thread;
                    const targetId = wasEditing && editingTargetIdSnapshot ? editingTargetIdSnapshot : optimisticMessageId;
                    const targetIdx = thread.messages.findIndex(m => m.id === targetId);
                    if (targetIdx !== -1) {
                        const syncedMessages = [...thread.messages];
                        syncedMessages[targetIdx] = createdMessage;
                        return { ...thread, messages: syncedMessages };
                    }

                    const existingIdx = thread.messages.findIndex(m => m.id === createdMessage.id);
                    if (existingIdx !== -1) {
                        const syncedMessages = [...thread.messages];
                        syncedMessages[existingIdx] = createdMessage;
                        return { ...thread, messages: syncedMessages };
                    }

                    return { ...thread, messages: [...thread.messages, createdMessage] };
                });
            }

            shouldRollbackOptimistic = false;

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
            if (shouldRollbackOptimistic) {
                rollbackOptimistic();
            }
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
        <div className="flex flex-col h-full p-4 pt-0 min-w-0 relative">
            <div ref={messagesContainerRef} className="flex-1 overflow-y-auto overflow-x-hidden mb-4 min-w-0">
                <div ref={messagesContentRef} className="space-y-4">
                    {currentThread.messages.map(message => (
                        <ChatMessageCard
                            key={message.id}
                            currentThread={currentThread}
                            message={message}
                            isLoading={localIsLoading}
                            selectedModel={selectedModel}
                            isDeleting={Boolean(deletingMessageIds?.has(message.id))}
                            onEditRequest={({ text, messageId, fileParts }) => {
                                handleInputChange(text);
                                setEditingTargetId(messageId);

                                const restoredAttachments = filePartsToAttachments(fileParts ?? []);
                                setAttachedFiles(restoredAttachments);
                                if (threadId) {
                                    saveThreadState(threadId, { attachedFiles: restoredAttachments });
                                }

                                // Focus input for editing
                                setTimeout(() => {
                                    textAreaRef.current?.focus();
                                    // Move caret to end
                                    const el = textAreaRef.current;
                                    if (el) {
                                        const len = el.value.length;
                                        el.setSelectionRange(len, len);
                                    }
                                }, 0);
                            }}
                            onBranchRequest={handleBranchRequest}
                        />
                    ))}
                    {localIsLoading &&
                        currentThread.messages &&
                        currentThread.messages.length > 0 &&
                        currentThread.messages[currentThread.messages.length - 1].message.role === 'user' && <TypingIndicator />}
                    <div ref={messagesEndRef} />
                </div>
            </div>

            {!followBottom && (
                <Button
                    onClick={() => {
                        setFollowBottom(true);
                        scrollToBottom();
                    }}
                    title={t('chat.followBottom')}
                    size="icon"
                    variant="outline"
                    className="scroll-to-bottom-button absolute w-8 h-8 rounded-full left-1/2 -translate-x-1/2 z-10 shadow-lg hover:scale-110 transition-transform duration-200 opacity-50 hover:opacity-40"
                    style={{ bottom: `${inputHeight + 16}px` }}
                >
                    <ArrowDown />
                </Button>
            )}

            <div ref={inputContainerRef} className="relative w-full">
                {/* File previews */}
                {attachedFiles.length > 0 && (
                    <div className="mb-4 flex flex-wrap gap-2">
                        {attachedFiles.map((attachment, index) => (
                            <div key={index} className="relative">
                                {attachment.mediaType?.startsWith('image/') && attachment.dataUrl ? (
                                    <img src={attachment.dataUrl} alt={`Upload ${index + 1}`} className="w-24 h-24 object-cover rounded-lg border" />
                                ) : (
                                    <div className="w-24 h-24 bg-muted border rounded-lg flex flex-col items-center justify-center p-2">
                                        <span className="text-xs text-muted-foreground text-center truncate w-full">
                                            {attachment.file.name.split('.').pop()?.toUpperCase() || 'FILE'}
                                        </span>
                                        <span className="text-xs text-muted-foreground mt-1 truncate w-full text-center">{attachment.file.name}</span>
                                    </div>
                                )}
                                <button
                                    onClick={() => handleRemoveFile(index)}
                                    className="absolute -top-2 -right-2 bg-red-500 text-white rounded-full w-6 h-6 flex items-center justify-center hover:bg-red-600"
                                >
                                    <XIcon className="w-4 h-4" />
                                </button>
                            </div>
                        ))}
                    </div>
                )}

                <div className="mb-4 rounded-2xl border border-dashed border-muted-foreground/30 bg-muted/20 p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                            <p className="text-sm font-semibold text-foreground">Workspace tools</p>
                            <p className="text-xs text-muted-foreground">Click to mention a tool so the model knows what it can run.</p>
                        </div>
                        <Badge variant="secondary" className="gap-1">
                            <Wrench className="h-3 w-3" />
                            Tool calling
                        </Badge>
                    </div>
                    <div className="mt-3 grid gap-2 sm:grid-cols-2">
                        {BUILT_IN_TOOL_HINTS.map(tool => (
                            <button
                                key={tool.name}
                                type="button"
                                onClick={() => handleInsertToolReference(tool.name)}
                                className="flex items-center justify-between rounded-xl border border-border/70 bg-background/40 px-3 py-2 text-left transition hover:border-primary/60 hover:bg-background"
                            >
                                <div className="flex items-center gap-3">
                                    <div className="flex h-9 w-9 items-center justify-center rounded-full bg-primary/10 text-primary">
                                        <Wrench className="h-4 w-4" />
                                    </div>
                                    <div>
                                        <p className="text-sm font-medium">{tool.name}</p>
                                        <p className="text-xs text-muted-foreground">{tool.description}</p>
                                    </div>
                                </div>
                                <span className="text-[11px] font-mono text-muted-foreground">{tool.example}</span>
                            </button>
                        ))}
                    </div>
                </div>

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
                        onImagePaste={(file, dataUrl) => handleFileSelect(file, dataUrl, file.type || 'image/png')}
                        placeholder={t('chat.typing')}
                        disabled={!selectedModel}
                    />
                    <PromptInputToolbar>
                        <PromptInputTools>
                            <PromptInputFileUpload
                                onFileSelect={handleFileSelect}
                                disabled={!selectedModel || localIsLoading}
                                accept="image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv"
                                maxSizeInMB={10}
                            />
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
                        <PromptInputSubmit
                            className="absolute right-1 bottom-1 rounded-full"
                            status={localIsLoading ? 'streaming' : 'ready'}
                            disabled={!selectedModel || (!input.trim() && attachedFiles.length === 0)}
                        />
                    </PromptInputToolbar>
                </PromptInput>
            </div>
        </div>
    );
}
