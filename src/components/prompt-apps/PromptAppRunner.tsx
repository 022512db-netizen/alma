import { useState, useCallback, useEffect, useMemo, useRef } from 'react';
import { createPortal } from 'react-dom';
import { useSafeNavigate } from '@/hooks/useSafeNavigate';
import { Button } from '@/components/ui/button';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n, useSettings } from '@/hooks';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { promptAppsApiClient } from '@/services/promptAppsApiClient';
import { newChatThreadManager } from '@/lib/newChatThreads';
import { History, Sparkles, Upload, X, ImageIcon, FileIcon, Copy, Check, ExternalLink, RefreshCw, StopCircle, Save } from 'lucide-react';
import { cn } from '@/lib/utils';
import { writeTextToClipboard, copyImageFromUrlToClipboard } from '@/lib/clipboard';
import type { PromptApp, PlaceholderConfig, ExecutePromptAppInput } from '@/types/prompt-app';
import { ExecutionHistory } from './ExecutionHistory';
import type { FileUIPart, TextUIPart, UIMessage } from 'ai';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';
import { BroadcastMessage, ChatMessage } from '@/services';
import { Response } from '@/components/ai-elements/response';
import { deltaAccumulator } from '@/lib/deltaAccumulator';
import type { MessageDeltaPayload } from '@/types/streaming';

interface PromptAppRunnerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    promptApp: PromptApp;
}

type InputValues = Record<string, unknown>;

function getDefaultValue(placeholder: PlaceholderConfig): unknown {
    if (placeholder.defaultValue !== undefined) {
        return placeholder.defaultValue;
    }
    switch (placeholder.type) {
        case 'checkbox':
            return false;
        case 'number':
            return placeholder.min ?? 0;
        default:
            return '';
    }
}

// Convert File to data URL
async function fileToDataUrl(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = e => resolve(e.target?.result as string);
        reader.onerror = reject;
        reader.readAsDataURL(file);
    });
}

// Extract text content from UIMessage parts
function extractTextFromParts(parts: UIMessage['parts']): string {
    return parts
        .filter((p): p is TextUIPart => p.type === 'text')
        .map(p => p.text)
        .join('\n');
}

// Extract file parts (images) from UIMessage parts
function extractFileParts(parts: UIMessage['parts']): FileUIPart[] {
    return parts.filter((p): p is FileUIPart => p.type === 'file');
}

// Convert data URL to Blob for better performance
function dataUrlToBlob(dataUrl: string): Blob | null {
    try {
        const [header, base64Data] = dataUrl.split(',');
        if (!header || !base64Data) return null;

        const mimeMatch = header.match(/data:([^;]+)/);
        const mimeType = mimeMatch ? mimeMatch[1] : 'image/png';

        const byteCharacters = atob(base64Data);
        const byteNumbers = new Array(byteCharacters.length);
        for (let i = 0; i < byteCharacters.length; i++) {
            byteNumbers[i] = byteCharacters.charCodeAt(i);
        }
        const byteArray = new Uint8Array(byteNumbers);
        return new Blob([byteArray], { type: mimeType });
    } catch {
        return null;
    }
}

// Optimized image component that converts data URL to blob URL
const OptimizedImage = ({
    src,
    alt,
    className,
    onClick,
    onContextMenu,
}: {
    src: string;
    alt: string;
    className?: string;
    onClick?: () => void;
    onContextMenu?: (event: React.MouseEvent<HTMLImageElement>) => void;
}) => {
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const [isLoaded, setIsLoaded] = useState(false);
    const blobUrlRef = useRef<string | null>(null);
    const isDataUrl = src.startsWith('data:');

    useEffect(() => {
        if (!isDataUrl) {
            setBlobUrl(null);
            return;
        }

        const blob = dataUrlToBlob(src);
        if (blob) {
            const url = URL.createObjectURL(blob);
            blobUrlRef.current = url;
            setBlobUrl(url);
        }

        return () => {
            if (blobUrlRef.current) {
                URL.revokeObjectURL(blobUrlRef.current);
                blobUrlRef.current = null;
            }
        };
    }, [src, isDataUrl]);

    const displaySrc = blobUrl || src;

    // Reset loaded state when src changes
    const prevDisplaySrcRef = useRef<string>(displaySrc);
    useEffect(() => {
        if (prevDisplaySrcRef.current !== displaySrc) {
            setIsLoaded(false);
            prevDisplaySrcRef.current = displaySrc;
        }
    }, [displaySrc]);

    return (
        <img
            src={displaySrc}
            alt={alt}
            className={`${className || ''} ${isLoaded ? '' : 'invisible'}`}
            onClick={onClick}
            onContextMenu={onContextMenu}
            onLoad={() => setIsLoaded(true)}
        />
    );
};

type ImageContextMenuState = {
    top: number;
    left: number;
    url: string;
    filename?: string;
};

export function PromptAppRunner({ open, onOpenChange, promptApp }: PromptAppRunnerProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { closeManager } = usePromptAppsContext();
    const navigate = useSafeNavigate();

    // Form state
    const [inputValues, setInputValues] = useState<InputValues>({});
    const [imageFilesMap, setImageFilesMap] = useState<Record<string, File[]>>({});
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);

    // Generation state
    const [isGenerating, setIsGenerating] = useState(false);
    const [generatedThreadId, setGeneratedThreadId] = useState<string | null>(null);
    const [resultMessage, setResultMessage] = useState<ChatMessage | null>(null);
    const [generationError, setGenerationError] = useState<string | null>(null);
    const [copied, setCopied] = useState(false);
    const [retryCount, setRetryCount] = useState(0);
    const MAX_IMAGE_RETRIES = 10;

    // Image context menu state
    const [imageMenuState, setImageMenuState] = useState<ImageContextMenuState | null>(null);
    const imageMenuRef = useRef<HTMLDivElement | null>(null);

    // Ref for triggerRegeneration to avoid circular dependency in useEffect
    const triggerRegenerationRef = useRef<(() => Promise<void>) | null>(null);
    const resultMessageRef = useRef<ChatMessage | null>(null);
    const imageFoundRef = useRef<boolean>(false);
    const retryCountRef = useRef<number>(0);

    // Has result to show
    const hasResult = resultMessage || generationError;

    // Reset state when dialog opens or promptApp changes
    useEffect(() => {
        if (open && promptApp) {
            const initialValues: InputValues = {};
            const initialImageFilesMap: Record<string, File[]> = {};
            for (const placeholder of promptApp.placeholders) {
                initialValues[placeholder.name] = getDefaultValue(placeholder);
                if (placeholder.type === 'image') {
                    initialImageFilesMap[placeholder.id] = [];
                }
            }
            setInputValues(initialValues);
            setImageFilesMap(initialImageFilesMap);
            setIsGenerating(false);
            setGeneratedThreadId(null);
            setResultMessage(null);
            resultMessageRef.current = null;
            imageFoundRef.current = false;
            retryCountRef.current = 0;
            setGenerationError(null);
            setCopied(false);
            setRetryCount(0);
        }
    }, [open, promptApp]);

    // Listen for generation events
    useEffect(() => {
        if (!generatedThreadId) return;

        const unsubscribe = newChatThreadManager.addListener((message: BroadcastMessage) => {
            // Only handle messages for our thread
            const threadId = (message.data as { threadId?: string; id?: string })?.threadId || (message.data as { id?: string })?.id;
            if (threadId !== generatedThreadId && (message.data as ChatMessage)?.threadId !== generatedThreadId) return;

            if (message.type === 'message_added') {
                const chatMessage = message.data as ChatMessage;
                // Initialize delta accumulator for new messages
                deltaAccumulator.initMessage(chatMessage);
                if (chatMessage.message.role === 'assistant') {
                    resultMessageRef.current = chatMessage;
                    setResultMessage(chatMessage);
                    if (promptApp.expectsImageResult && !imageFoundRef.current) {
                        const fileParts = extractFileParts(chatMessage.message.parts);
                        if (fileParts.some(part => part.mediaType?.startsWith('image/'))) {
                            imageFoundRef.current = true;
                        }
                    }
                }
            } else if (message.type === 'message_delta') {
                // Handle delta-based streaming updates
                const deltaPayload = message.data as MessageDeltaPayload;
                const updatedMessage = deltaAccumulator.applyDeltas(deltaPayload);
                if (updatedMessage && updatedMessage.message.role === 'assistant') {
                    resultMessageRef.current = updatedMessage;
                    setResultMessage(updatedMessage);
                    if (promptApp.expectsImageResult && !imageFoundRef.current) {
                        const fileParts = extractFileParts(updatedMessage.message.parts);
                        if (fileParts.some(part => part.mediaType?.startsWith('image/'))) {
                            imageFoundRef.current = true;
                        }
                    }
                }
            } else if (message.type === 'message_updated' || message.type === 'message_streaming') {
                const chatMessage = message.data as ChatMessage;
                // Sync accumulator for full message updates
                deltaAccumulator.syncMessage(chatMessage);
                if (chatMessage.message.role === 'assistant') {
                    resultMessageRef.current = chatMessage;
                    setResultMessage(chatMessage);
                    if (promptApp.expectsImageResult && !imageFoundRef.current) {
                        const fileParts = extractFileParts(chatMessage.message.parts);
                        if (fileParts.some(part => part.mediaType?.startsWith('image/'))) {
                            imageFoundRef.current = true;
                        }
                    }
                }
            } else if (message.type === 'thread_generating') {
                const threadData = message.data as { id: string; isGenerating: boolean };
                if (!threadData.isGenerating) {
                    setIsGenerating(false);
                }
            } else if (message.type === 'generation_error' || message.type === 'error') {
                const errorData = message.data as { threadId?: string; error: string };
                // Ignore AbortError when user clicks stop
                if (errorData.error?.includes('aborted') || errorData.error?.includes('AbortError')) {
                    setIsGenerating(false);
                    return;
                }
                setGenerationError(errorData.error || t('errors.generationError') || 'Generation failed');
                setIsGenerating(false);
            } else if (message.type === 'generation_completed') {
                if (!promptApp.expectsImageResult) {
                    setIsGenerating(false);
                    return;
                }

                // Always fetch the latest thread data to get complete message with image
                const checkResultAndRetry = async () => {
                    try {
                        const thread = await newChatThreadManager.getThread(generatedThreadId);
                        // Find the latest assistant message (last one in the list)
                        const assistantMessages = thread?.messages.filter(m => m.message.role === 'assistant') || [];
                        const assistantMessage = assistantMessages[assistantMessages.length - 1];

                        // Update the ref if we have an assistant message
                        if (assistantMessage) {
                            resultMessageRef.current = assistantMessage;
                            setResultMessage(assistantMessage);

                            const fileParts = extractFileParts(assistantMessage.message.parts);
                            const hasImageInResult = fileParts.some(part => part.mediaType?.startsWith('image/'));

                            if (hasImageInResult) {
                                imageFoundRef.current = true;
                                setIsGenerating(false);
                                return;
                            }
                        }

                        // No image found (or no assistant message), retry if under limit
                        const newCount = retryCountRef.current + 1;
                        retryCountRef.current = newCount;
                        setRetryCount(newCount);

                        if (newCount <= MAX_IMAGE_RETRIES) {
                            setTimeout(() => {
                                triggerRegenerationRef.current?.();
                            }, 100);
                        } else {
                            setIsGenerating(false);
                            const fallbackError = `No image generated after ${MAX_IMAGE_RETRIES} attempts`;
                            setGenerationError(t('promptApps.runner.maxRetriesReached') || fallbackError);
                        }
                    } catch (error) {
                        console.error('Failed to check result:', error);
                        setIsGenerating(false);
                    }
                };

                checkResultAndRetry();
            }
        });

        return () => unsubscribe();
    }, [generatedThreadId, t, promptApp.expectsImageResult]);

    // Get all image placeholders for paste handling
    const imagePlaceholders = useMemo(() => {
        return promptApp.placeholders.filter(p => p.type === 'image');
    }, [promptApp.placeholders]);

    // Handle paste at dialog level for image placeholders (targets first empty image placeholder)
    useEffect(() => {
        if (!open || imagePlaceholders.length === 0) return;

        const handlePaste = (e: ClipboardEvent) => {
            const activeElement = document.activeElement;
            if (activeElement instanceof HTMLInputElement || activeElement instanceof HTMLTextAreaElement) {
                return;
            }

            const items = e.clipboardData?.items;
            if (!items) return;

            const pastedImages: File[] = [];
            for (const item of Array.from(items)) {
                if (item.type.startsWith('image/')) {
                    const file = item.getAsFile();
                    if (file) {
                        const timestamp = new Date().toISOString().replace(/[:.]/g, '-');
                        const extension = file.type.split('/')[1] || 'png';
                        const namedFile = new File([file], `pasted-image-${timestamp}.${extension}`, { type: file.type });
                        pastedImages.push(namedFile);
                    }
                }
            }

            if (pastedImages.length > 0) {
                e.preventDefault();

                setImageFilesMap(prev => {
                    // Find the first empty image placeholder, or first multiple placeholder if all have images
                    let targetPlaceholder = imagePlaceholders.find(p => (prev[p.id] || []).length === 0);

                    // If all have images, find first multiple placeholder to append to
                    if (!targetPlaceholder) {
                        targetPlaceholder = imagePlaceholders.find(p => p.multiple);
                    }

                    // If still no target (all single placeholders are filled), use the first one to replace
                    if (!targetPlaceholder) {
                        targetPlaceholder = imagePlaceholders[0];
                    }

                    const placeholderId = targetPlaceholder.id;
                    const isMultiple = targetPlaceholder.multiple;

                    return {
                        ...prev,
                        [placeholderId]: isMultiple ? [...(prev[placeholderId] || []), ...pastedImages] : pastedImages.slice(0, 1),
                    };
                });
            }
        };

        document.addEventListener('paste', handlePaste);
        return () => document.removeEventListener('paste', handlePaste);
    }, [open, imagePlaceholders]);

    const handleValueChange = useCallback((name: string, value: unknown) => {
        setInputValues(prev => ({ ...prev, [name]: value }));
    }, []);

    const isValid = useMemo(() => {
        for (const placeholder of promptApp.placeholders) {
            if (placeholder.required) {
                if (placeholder.type === 'image') {
                    const files = imageFilesMap[placeholder.id] || [];
                    if (files.length === 0) {
                        return false;
                    }
                } else {
                    const value = inputValues[placeholder.name];
                    if (value === undefined || value === null || value === '') {
                        return false;
                    }
                }
            }
        }
        return true;
    }, [promptApp.placeholders, inputValues, imageFilesMap]);

    const handleGenerate = useCallback(async () => {
        if (!isValid) return;

        setIsGenerating(true);
        setGenerationError(null);
        setResultMessage(null);
        retryCountRef.current = 0;
        setRetryCount(0);

        // Collect all image files from the map
        const allImageFiles = Object.values(imageFilesMap).flat();

        try {
            // Execute the prompt app via API - this creates the thread on the server
            const executeInput: ExecutePromptAppInput = {
                inputValues,
                attachmentCount: allImageFiles.length,
            };

            const result = await promptAppsApiClient.executePromptApp(promptApp.id, executeInput);
            const threadId = result.thread.id;
            setGeneratedThreadId(threadId);

            // Build message parts with text and file attachments
            const parts: (TextUIPart | FileUIPart)[] = [{ type: 'text', text: result.generatedPrompt }];

            // Convert file attachments to data URLs and add as FileUIParts
            for (const file of allImageFiles) {
                const dataUrl = await fileToDataUrl(file);
                const mediaType = file.type || 'application/octet-stream';
                parts.push({
                    type: 'file',
                    mediaType: mediaType === 'application/json' || mediaType.startsWith('text/') ? 'text/plain' : mediaType,
                    url: dataUrl,
                    filename: file.name,
                } as FileUIPart);
            }

            // Send user message and trigger AI generation in a single request
            const updatedThread = await newChatThreadManager.getThread(threadId);
            const model = promptApp.model || updatedThread?.model || settings?.chat?.defaultModel;

            if (model) {
                const toolsForApi = promptApp.tools ? (promptApp.tools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : promptApp.tools) : undefined;

                await newChatThreadManager.generateResponse(
                    threadId,
                    model,
                    { role: 'user', parts },
                    {
                        tools: toolsForApi,
                        reasoningEffort: promptApp.reasoningEffort || undefined,
                    }
                );
            } else {
                setGenerationError('No model available for AI generation');
                setIsGenerating(false);
            }
        } catch (error) {
            console.error('Failed to generate:', error);
            setGenerationError(error instanceof Error ? error.message : 'Generation failed');
            setIsGenerating(false);
        }
    }, [isValid, inputValues, imageFilesMap, promptApp, settings]);

    const handleStop = useCallback(async () => {
        if (!generatedThreadId) return;
        try {
            await newChatThreadManager.stopGeneration(generatedThreadId);
        } catch (error) {
            console.error('Failed to stop generation:', error);
        }
    }, [generatedThreadId]);

    // Trigger regeneration on the same thread for image retry
    const triggerRegeneration = useCallback(async () => {
        if (!generatedThreadId) return;

        setIsGenerating(true);

        try {
            const updatedThread = await newChatThreadManager.getThread(generatedThreadId);
            const model = promptApp.model || updatedThread?.model || settings?.chat?.defaultModel;

            if (model && updatedThread) {
                const toolsForApi = promptApp.tools ? (promptApp.tools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : promptApp.tools) : undefined;

                const messageToRetry = resultMessageRef.current;

                if (messageToRetry) {
                    // If we have an existing assistant message, retry it (create new version)
                    // Retry mode: pass null for userMessage, backend will read messages from DB
                    await newChatThreadManager.generateResponse(generatedThreadId, model, null, {
                        tools: toolsForApi,
                        reasoningEffort: promptApp.reasoningEffort || undefined,
                        retryOfMessageId: messageToRetry.id,
                    });
                } else {
                    // No assistant message exists, find user message and retry from there
                    const userMessage = updatedThread.messages.find(m => m.message.role === 'user');
                    if (userMessage) {
                        // Retry mode: regenerate response after user message
                        await newChatThreadManager.generateResponse(generatedThreadId, model, null, {
                            tools: toolsForApi,
                            reasoningEffort: promptApp.reasoningEffort || undefined,
                        });
                    }
                }
            } else {
                setGenerationError('No model available for AI generation');
                setIsGenerating(false);
            }
        } catch (error) {
            console.error('Failed to regenerate:', error);
            setGenerationError(error instanceof Error ? error.message : 'Regeneration failed');
            setIsGenerating(false);
        }
    }, [generatedThreadId, promptApp, settings]);

    // Keep ref in sync with callback
    useEffect(() => {
        triggerRegenerationRef.current = triggerRegeneration;
    }, [triggerRegeneration]);

    const handleCopy = useCallback(async () => {
        if (!resultMessage) return;
        const text = extractTextFromParts(resultMessage.message.parts);
        await writeTextToClipboard(text);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
    }, [resultMessage]);

    const handleOpenThread = useCallback(() => {
        if (!generatedThreadId) return;
        onOpenChange(false);
        closeManager();
        if (navigate) {
            navigate(`/chat/${generatedThreadId}`);
        }
    }, [generatedThreadId, navigate, onOpenChange, closeManager]);

    const handleRerun = useCallback((values: Record<string, unknown>) => {
        setInputValues(values);
        setIsHistoryOpen(false);
    }, []);

    const handleClear = useCallback(() => {
        setGeneratedThreadId(null);
        setResultMessage(null);
        setGenerationError(null);
    }, []);

    // Image context menu handlers
    const hideImageMenu = useCallback(() => {
        setImageMenuState(null);
    }, []);

    const handleImageContextMenu = useCallback((event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => {
        event.preventDefault();
        event.stopPropagation();
        setImageMenuState({
            url,
            filename,
            left: event.clientX,
            top: event.clientY + 8,
        });
    }, []);

    const openImageInLightbox = useCallback(async (url: string, filename?: string) => {
        if (typeof window === 'undefined' || !window.lightboxWindow?.open) return;
        try {
            await window.lightboxWindow.open({
                images: [
                    {
                        id: url,
                        mediaType: 'image/png',
                        filename,
                        url,
                    },
                ],
                currentIndex: 0,
            });
        } catch (error) {
            console.error('Failed to open image in lightbox:', error);
        }
    }, []);

    const copyImageToClipboard = useCallback(async (url: string) => {
        try {
            await copyImageFromUrlToClipboard(url);
        } catch (error) {
            console.error('Failed to copy image:', error);
        }
    }, []);

    const saveImageToDisk = useCallback(async (url: string, filename?: string) => {
        try {
            const response = await fetch(url);
            const blob = await response.blob();
            const objectUrl = URL.createObjectURL(blob);
            const ext = blob.type.split('/')[1] || 'png';
            const downloadName = filename || `image-${Date.now()}.${ext}`;
            const link = document.createElement('a');
            link.href = objectUrl;
            link.download = downloadName;
            document.body.appendChild(link);
            link.click();
            document.body.removeChild(link);
            URL.revokeObjectURL(objectUrl);
        } catch (error) {
            console.error('Failed to save image:', error);
        }
    }, []);

    const handleImageMenuAction = useCallback(
        async (action: 'copy' | 'open' | 'save') => {
            if (!imageMenuState) return;
            const { url, filename } = imageMenuState;
            try {
                if (action === 'copy') {
                    await copyImageToClipboard(url);
                } else if (action === 'open') {
                    await openImageInLightbox(url, filename);
                } else if (action === 'save') {
                    await saveImageToDisk(url, filename);
                }
            } catch (error) {
                console.error('Image action failed:', error);
            } finally {
                hideImageMenu();
            }
        },
        [imageMenuState, copyImageToClipboard, openImageInLightbox, saveImageToDisk, hideImageMenu]
    );

    // Close image menu on click outside or escape
    useEffect(() => {
        if (!imageMenuState) return;
        const handleMouseDown = (event: MouseEvent) => {
            if (imageMenuRef.current && !imageMenuRef.current.contains(event.target as Node)) {
                hideImageMenu();
            }
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                hideImageMenu();
            }
        };
        document.addEventListener('mousedown', handleMouseDown);
        window.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('mousedown', handleMouseDown);
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [imageMenuState, hideImageMenu]);

    // Image context menu portal
    const imageMenuPortal =
        imageMenuState && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={imageMenuRef}
                      role="menu"
                      style={{ top: imageMenuState.top, left: imageMenuState.left }}
                      className="fixed z-[2050] min-w-[200px] overflow-hidden select-none rounded-xl border bg-popover/95 p-1 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground [&>button]:rounded-md [&>button]:mb-0.5 [&>button:last-child]:mb-0"
                      onClick={event => event.stopPropagation()}
                      onContextMenu={event => event.preventDefault()}
                  >
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('copy')}
                      >
                          <Copy className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.copyImage') || 'Copy Image'}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('open')}
                      >
                          <ExternalLink className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.openImage') || 'Open in Preview'}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('save')}
                      >
                          <Save className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.saveImage') || 'Save Image'}
                      </button>
                  </div>,
                  document.body
              )
            : null;

    return (
        <>
            <Dialog open={open} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-xl max-h-[90vh] overflow-hidden flex flex-col">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2">
                            <TwemojiIcon emoji={promptApp.icon || '📝'} className="text-2xl" />
                            <span>{promptApp.name}</span>
                            <Button
                                variant="ghost"
                                size="sm"
                                onClick={() => setIsHistoryOpen(true)}
                                className="ml-auto"
                                title={t('promptApps.history.title') || 'History'}
                            >
                                <History size={16} />
                            </Button>
                        </DialogTitle>
                        {promptApp.description && <DialogDescription>{promptApp.description}</DialogDescription>}
                    </DialogHeader>

                    <div className="flex-1 overflow-y-auto space-y-4 px-6 py-4">
                        {/* Form inputs */}
                        {promptApp.placeholders.length === 0 ? (
                            <div className="text-sm text-muted-foreground text-center py-4">
                                {t('promptApps.runner.noPlaceholders') || 'This prompt app has no input fields.'}
                            </div>
                        ) : (
                            promptApp.placeholders.map(placeholder =>
                                placeholder.type === 'image' ? (
                                    <div key={placeholder.id} className="space-y-2">
                                        <Label className="flex items-center gap-1">
                                            {placeholder.label || placeholder.name}
                                            {placeholder.required && <span className="text-destructive">*</span>}
                                        </Label>
                                        <ImageUploader
                                            files={imageFilesMap[placeholder.id] || []}
                                            onChange={files =>
                                                setImageFilesMap(prev => ({
                                                    ...prev,
                                                    [placeholder.id]: files,
                                                }))
                                            }
                                            multiple={placeholder.multiple}
                                            t={t}
                                        />
                                    </div>
                                ) : (
                                    <PlaceholderInput
                                        key={placeholder.id}
                                        placeholder={placeholder}
                                        value={inputValues[placeholder.name]}
                                        onChange={value => handleValueChange(placeholder.name, value)}
                                        t={t}
                                    />
                                )
                            )
                        )}

                        {/* Result area */}
                        {(isGenerating || hasResult) && (
                            <div className="border-t pt-4 mt-4">
                                {/* Result header */}
                                <div className="flex items-center gap-2 mb-3">
                                    <div className="text-sm font-medium flex items-center gap-2">
                                        {isGenerating ? (
                                            <>
                                                <div className="flex items-center gap-1">
                                                    <div className="w-1.5 h-1.5 rounded-full bg-primary animate-bounce [animation-delay:-0.3s]" />
                                                    <div className="w-1.5 h-1.5 rounded-full bg-primary animate-bounce [animation-delay:-0.15s]" />
                                                    <div className="w-1.5 h-1.5 rounded-full bg-primary animate-bounce" />
                                                </div>
                                                <span>
                                                    {retryCount > 0
                                                        ? t('promptApps.runner.retrying', { count: retryCount, max: MAX_IMAGE_RETRIES }) ||
                                                          `Retrying for image (${retryCount}/${MAX_IMAGE_RETRIES})...`
                                                        : t('promptApps.runner.generating') || 'Generating...'}
                                                </span>
                                            </>
                                        ) : (
                                            <span>{t('promptApps.runner.result') || 'Result'}</span>
                                        )}
                                    </div>
                                    <div className="flex-1" />
                                    {isGenerating ? (
                                        <Button variant="ghost" size="sm" onClick={handleStop} className="gap-1 h-7 text-xs">
                                            <StopCircle size={12} />
                                            {t('common.stop') || 'Stop'}
                                        </Button>
                                    ) : (
                                        resultMessage && (
                                            <div className="flex items-center gap-1">
                                                <Button variant="ghost" size="sm" onClick={handleCopy} className="gap-1 h-7 text-xs">
                                                    {copied ? <Check size={12} /> : <Copy size={12} />}
                                                    {copied ? t('common.copied') || 'Copied' : t('common.copy') || 'Copy'}
                                                </Button>
                                                <Button variant="ghost" size="sm" onClick={handleOpenThread} className="gap-1 h-7 text-xs">
                                                    <ExternalLink size={12} />
                                                    {t('promptApps.runner.openThread') || 'Open'}
                                                </Button>
                                                <Button variant="ghost" size="sm" onClick={handleClear} className="gap-1 h-7 text-xs">
                                                    <X size={12} />
                                                </Button>
                                            </div>
                                        )
                                    )}
                                </div>

                                {/* Result content */}
                                <div className="bg-muted/30 rounded-lg p-4 max-h-[300px] overflow-y-auto relative">
                                    {generationError ? (
                                        <div className="text-sm text-destructive">{generationError}</div>
                                    ) : resultMessage ? (
                                        <>
                                            {/* Render text content */}
                                            {extractTextFromParts(resultMessage.message.parts) && (
                                                <Response className="text-sm">{extractTextFromParts(resultMessage.message.parts)}</Response>
                                            )}
                                            {/* Render image/file content */}
                                            {extractFileParts(resultMessage.message.parts).length > 0 && (
                                                <div className="flex flex-wrap gap-2 mt-2">
                                                    {extractFileParts(resultMessage.message.parts).map((filePart, index) =>
                                                        filePart.mediaType?.startsWith('image/') ? (
                                                            <OptimizedImage
                                                                key={index}
                                                                src={filePart.url}
                                                                alt={filePart.filename || 'Generated image'}
                                                                className="max-h-48 w-auto rounded-lg border border-black/10 dark:border-white/10 object-contain cursor-pointer hover:opacity-90 transition-opacity"
                                                                onClick={() => openImageInLightbox(filePart.url, filePart.filename)}
                                                                onContextMenu={event => handleImageContextMenu(event, filePart.url, filePart.filename)}
                                                            />
                                                        ) : (
                                                            <div
                                                                key={index}
                                                                className="rounded-md border border-dashed border-black/20 dark:border-white/20 bg-black/5 dark:bg-white/5 px-3 py-2 text-xs text-muted-foreground"
                                                            >
                                                                {filePart.filename || 'attachment'} ({filePart.mediaType || 'file'})
                                                            </div>
                                                        )
                                                    )}
                                                </div>
                                            )}
                                            {generatedThreadId && (
                                                <button
                                                    onClick={handleOpenThread}
                                                    className="absolute bottom-2 right-2 text-[10px] text-muted-foreground/50 hover:text-muted-foreground transition-colors"
                                                >
                                                    {t('promptApps.runner.viewInChat') || 'View in Chat →'}
                                                </button>
                                            )}
                                        </>
                                    ) : isGenerating ? (
                                        <div className="text-sm text-muted-foreground">
                                            {t('promptApps.runner.pleaseWait') || 'Please wait while AI processes your request...'}
                                        </div>
                                    ) : null}
                                </div>
                            </div>
                        )}
                    </div>

                    {/* Footer */}
                    <div className="flex items-center justify-end gap-2 px-6 py-4 border-t shrink-0">
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            {t('common.cancel') || 'Cancel'}
                        </Button>
                        <Button onClick={handleGenerate} disabled={!isValid || isGenerating} className="gap-1">
                            {isGenerating ? (
                                <>
                                    <div className="flex items-center gap-0.5">
                                        <div className="w-1 h-1 rounded-full bg-current animate-bounce [animation-delay:-0.3s]" />
                                        <div className="w-1 h-1 rounded-full bg-current animate-bounce [animation-delay:-0.15s]" />
                                        <div className="w-1 h-1 rounded-full bg-current animate-bounce" />
                                    </div>
                                    {t('promptApps.runner.generating') || 'Generating...'}
                                </>
                            ) : hasResult ? (
                                <>
                                    <RefreshCw size={16} />
                                    {t('promptApps.runner.regenerate') || 'Regenerate'}
                                </>
                            ) : (
                                <>
                                    <Sparkles size={16} />
                                    {t('promptApps.runner.generate') || 'Generate'}
                                </>
                            )}
                        </Button>
                    </div>
                </DialogContent>
            </Dialog>

            <ExecutionHistory
                open={isHistoryOpen}
                onOpenChange={setIsHistoryOpen}
                promptApp={promptApp}
                onRerun={handleRerun}
                onNavigateToChat={() => {
                    onOpenChange(false);
                    closeManager();
                }}
            />

            {imageMenuPortal}
        </>
    );
}

// ============================================
// ImageUploader - Fully controlled by parent
// ============================================

interface ImageUploaderProps {
    files: File[];
    onChange: (files: File[]) => void;
    multiple?: boolean;
    t: (key: string) => string;
}

function ImageUploader({ files, onChange, multiple = false, t }: ImageUploaderProps) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [isDragging, setIsDragging] = useState(false);
    const [previews, setPreviews] = useState<Map<string, string>>(new Map());

    // Generate preview URLs
    useEffect(() => {
        const newPreviews = new Map<string, string>();
        files.forEach(file => {
            if (file.type.startsWith('image/')) {
                newPreviews.set(file.name + file.size, URL.createObjectURL(file));
            }
        });
        setPreviews(newPreviews);
        return () => newPreviews.forEach(url => URL.revokeObjectURL(url));
    }, [files]);

    const handleClick = () => inputRef.current?.click();

    const handleFiles = (newFiles: File[]) => {
        if (multiple) {
            onChange([...files, ...newFiles]);
        } else {
            // Single mode: replace with new file (only take first one)
            onChange(newFiles.slice(0, 1));
        }
    };

    const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
        if (e.target.files?.length) {
            handleFiles(Array.from(e.target.files));
            e.target.value = ''; // Reset so same file can be selected again
        }
    };

    const handleDrop = (e: React.DragEvent) => {
        e.preventDefault();
        setIsDragging(false);
        if (e.dataTransfer.files?.length) {
            handleFiles(Array.from(e.dataTransfer.files));
        }
    };

    const handleRemove = (index: number) => {
        onChange(files.filter((_, i) => i !== index));
    };

    return (
        <div className="space-y-2">
            <input ref={inputRef} type="file" accept="image/*" multiple={multiple} onChange={handleInputChange} className="hidden" />

            {files.length === 0 ? (
                <div
                    onClick={handleClick}
                    onDragOver={e => {
                        e.preventDefault();
                        setIsDragging(true);
                    }}
                    onDragLeave={e => {
                        e.preventDefault();
                        setIsDragging(false);
                    }}
                    onDrop={handleDrop}
                    className={cn(
                        'border-2 border-dashed rounded-lg p-6 cursor-pointer transition-colors',
                        'flex flex-col items-center justify-center gap-2 text-center',
                        'hover:border-primary/50 hover:bg-muted/50',
                        isDragging ? 'border-primary bg-primary/5' : 'border-muted-foreground/25'
                    )}
                >
                    <div className="w-10 h-10 rounded-full bg-muted flex items-center justify-center">
                        <Upload className="w-5 h-5 text-muted-foreground" />
                    </div>
                    <div className="text-sm text-muted-foreground">
                        <span className="font-medium text-foreground">{t('promptApps.runner.clickToUpload') || 'Click to upload'}</span>
                        <span> {t('promptApps.runner.orDragDrop') || 'or drag and drop'}</span>
                    </div>
                    <div className="text-xs text-muted-foreground">
                        {t('promptApps.runner.pasteHint') || 'PNG, JPG, GIF, WebP • Paste from clipboard supported'}
                    </div>
                </div>
            ) : (
                <div className="space-y-2">
                    <div className={cn('grid gap-2', multiple ? 'grid-cols-3' : 'grid-cols-1')}>
                        {files.map((file, index) => (
                            <div
                                key={file.name + file.size + index}
                                className={cn(
                                    'relative group rounded-lg overflow-hidden bg-muted border',
                                    multiple ? 'aspect-square' : 'max-h-48',
                                    !multiple && 'cursor-pointer'
                                )}
                                onClick={!multiple ? handleClick : undefined}
                            >
                                {previews.get(file.name + file.size) ? (
                                    <img
                                        src={previews.get(file.name + file.size)}
                                        alt={file.name}
                                        className={cn('w-full h-full', multiple ? 'object-cover' : 'object-contain')}
                                    />
                                ) : (
                                    <div className="w-full h-full flex items-center justify-center">
                                        <ImageIcon className="w-8 h-8 text-muted-foreground" />
                                    </div>
                                )}
                                <Button
                                    type="button"
                                    variant="destructive"
                                    size="icon"
                                    className="absolute top-1 right-1 h-6 w-6 rounded-full opacity-0 group-hover:opacity-100 transition-opacity"
                                    onClick={e => {
                                        e.stopPropagation();
                                        handleRemove(index);
                                    }}
                                >
                                    <X className="w-3 h-3" />
                                </Button>
                                <div className="absolute bottom-0 left-0 right-0 bg-black/60 px-1 py-0.5">
                                    <div className="text-[10px] text-white truncate">{file.name}</div>
                                </div>
                            </div>
                        ))}
                        {/* Add more button - only show in multiple mode */}
                        {multiple && (
                            <div
                                onClick={handleClick}
                                onDragOver={e => {
                                    e.preventDefault();
                                    setIsDragging(true);
                                }}
                                onDragLeave={e => {
                                    e.preventDefault();
                                    setIsDragging(false);
                                }}
                                onDrop={handleDrop}
                                className={cn(
                                    'aspect-square rounded-lg border-2 border-dashed cursor-pointer transition-colors',
                                    'flex flex-col items-center justify-center gap-1',
                                    'hover:border-primary/50 hover:bg-muted/50',
                                    isDragging ? 'border-primary bg-primary/5' : 'border-muted-foreground/25'
                                )}
                            >
                                <Upload className="w-5 h-5 text-muted-foreground" />
                                <span className="text-xs text-muted-foreground">{t('promptApps.runner.addMore') || 'Add'}</span>
                            </div>
                        )}
                    </div>
                    {multiple && (
                        <p className="text-xs text-muted-foreground text-center">
                            {t('promptApps.runner.pasteToAdd') || 'Paste from clipboard to add more images'}
                        </p>
                    )}
                    {!multiple && (
                        <p className="text-xs text-muted-foreground text-center">{t('promptApps.runner.clickToReplace') || 'Click image to replace'}</p>
                    )}
                </div>
            )}
        </div>
    );
}

// ============================================
// PlaceholderInput - For non-image types
// ============================================

interface PlaceholderInputProps {
    placeholder: PlaceholderConfig;
    value: unknown;
    onChange: (value: unknown) => void;
    t: (key: string) => string;
}

function PlaceholderInput({ placeholder, value, onChange, t }: PlaceholderInputProps) {
    const label = placeholder.label || placeholder.name;
    const isRequired = placeholder.required;

    return (
        <div className="space-y-2">
            <Label className="flex items-center gap-1">
                {label}
                {isRequired && <span className="text-destructive">*</span>}
            </Label>

            {placeholder.type === 'text' && (
                <Input value={String(value || '')} onChange={e => onChange(e.target.value)} placeholder={placeholder.placeholder} />
            )}

            {placeholder.type === 'textarea' && (
                <Textarea
                    value={String(value || '')}
                    onChange={e => onChange(e.target.value)}
                    placeholder={placeholder.placeholder}
                    className="min-h-[100px]"
                />
            )}

            {placeholder.type === 'select' && (
                <Select value={String(value || '')} onValueChange={onChange}>
                    <SelectTrigger>
                        <SelectValue placeholder={placeholder.placeholder || t('promptApps.runner.selectOption') || 'Select an option'} />
                    </SelectTrigger>
                    <SelectContent>
                        {(placeholder.options || []).map(option => (
                            <SelectItem key={option} value={option}>
                                {option}
                            </SelectItem>
                        ))}
                    </SelectContent>
                </Select>
            )}

            {placeholder.type === 'number' && (
                <Input
                    type="number"
                    value={value as number}
                    onChange={e => onChange(e.target.value ? Number(e.target.value) : '')}
                    placeholder={placeholder.placeholder}
                    min={placeholder.min}
                    max={placeholder.max}
                />
            )}

            {placeholder.type === 'checkbox' && (
                <div className="flex items-center gap-2">
                    <Checkbox checked={value as boolean} onCheckedChange={checked => onChange(checked)} />
                    {placeholder.placeholder && <span className="text-sm text-muted-foreground">{placeholder.placeholder}</span>}
                </div>
            )}

            {placeholder.type === 'date' && <Input type="date" value={String(value || '')} onChange={e => onChange(e.target.value)} />}

            {placeholder.type === 'file' && <FileUploader multiple={placeholder.multiple} accept={placeholder.accept} t={t} />}
        </div>
    );
}

// ============================================
// FileUploader - Self-contained for file type
// ============================================

interface FileUploaderProps {
    multiple?: boolean;
    accept?: string;
    t: (key: string) => string;
}

function FileUploader({ multiple, accept, t }: FileUploaderProps) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [files, setFiles] = useState<File[]>([]);

    const handleClick = () => inputRef.current?.click();

    const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
        if (e.target.files?.length) {
            setFiles(prev => (multiple ? [...prev, ...Array.from(e.target.files!)] : Array.from(e.target.files!)));
            e.target.value = '';
        }
    };

    const handleRemove = (index: number) => {
        setFiles(prev => prev.filter((_, i) => i !== index));
    };

    return (
        <div className="space-y-2">
            <input ref={inputRef} type="file" accept={accept || '*/*'} multiple={multiple} onChange={handleInputChange} className="hidden" />

            {files.length === 0 ? (
                <div
                    onClick={handleClick}
                    className={cn(
                        'border-2 border-dashed rounded-lg p-6 cursor-pointer transition-colors',
                        'flex flex-col items-center justify-center gap-2 text-center',
                        'hover:border-primary/50 hover:bg-muted/50',
                        'border-muted-foreground/25'
                    )}
                >
                    <div className="w-10 h-10 rounded-full bg-muted flex items-center justify-center">
                        <Upload className="w-5 h-5 text-muted-foreground" />
                    </div>
                    <div className="text-sm text-muted-foreground">
                        <span className="font-medium text-foreground">{t('promptApps.runner.clickToUpload') || 'Click to upload'}</span>
                    </div>
                    <div className="text-xs text-muted-foreground">{t('promptApps.runner.anyFile') || 'Any file type'}</div>
                </div>
            ) : (
                <div className="space-y-2">
                    {files.map((file, index) => (
                        <div key={index} className="flex items-center gap-2 p-2 rounded-md bg-muted/50 group">
                            <div className="w-8 h-8 rounded bg-muted flex items-center justify-center shrink-0">
                                <FileIcon className="w-4 h-4 text-muted-foreground" />
                            </div>
                            <div className="flex-1 min-w-0">
                                <div className="text-sm font-medium truncate">{file.name}</div>
                                <div className="text-xs text-muted-foreground">{(file.size / 1024).toFixed(1)} KB</div>
                            </div>
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                className="opacity-0 group-hover:opacity-100 h-6 w-6 p-0"
                                onClick={() => handleRemove(index)}
                            >
                                <X className="w-4 h-4" />
                            </Button>
                        </div>
                    ))}
                    <Button type="button" variant="outline" size="sm" onClick={handleClick} className="w-full">
                        <Upload className="w-4 h-4 mr-2" />
                        {t('promptApps.runner.addMore') || 'Add more'}
                    </Button>
                </div>
            )}
        </div>
    );
}
