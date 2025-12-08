import { useState, useCallback, useEffect, useMemo, useRef } from 'react';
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
import { History, Sparkles, Upload, X, ImageIcon, FileIcon, Copy, Check, ExternalLink, RefreshCw, StopCircle } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { PromptApp, PlaceholderConfig, ExecutePromptAppInput } from '@/types/prompt-app';
import { ExecutionHistory } from './ExecutionHistory';
import type { FileUIPart, TextUIPart, UIMessage } from 'ai';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';
import { BroadcastMessage, ChatMessage } from '@/services';
import { Response } from '@/components/ai-elements/response';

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

export function PromptAppRunner({ open, onOpenChange, promptApp }: PromptAppRunnerProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { closeManager } = usePromptAppsContext();
    const navigate = useSafeNavigate();

    // Form state
    const [inputValues, setInputValues] = useState<InputValues>({});
    const [imageFiles, setImageFiles] = useState<File[]>([]);
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);

    // Generation state
    const [isGenerating, setIsGenerating] = useState(false);
    const [generatedThreadId, setGeneratedThreadId] = useState<string | null>(null);
    const [resultMessage, setResultMessage] = useState<ChatMessage | null>(null);
    const [generationError, setGenerationError] = useState<string | null>(null);
    const [copied, setCopied] = useState(false);

    // Check if there's an image placeholder
    const hasImagePlaceholder = useMemo(() => {
        return promptApp.placeholders.some(p => p.type === 'image');
    }, [promptApp.placeholders]);

    // Has result to show
    const hasResult = resultMessage || generationError;

    // Reset state when dialog opens or promptApp changes
    useEffect(() => {
        if (open && promptApp) {
            const initialValues: InputValues = {};
            for (const placeholder of promptApp.placeholders) {
                initialValues[placeholder.name] = getDefaultValue(placeholder);
            }
            setInputValues(initialValues);
            setImageFiles([]);
            setIsGenerating(false);
            setGeneratedThreadId(null);
            setResultMessage(null);
            setGenerationError(null);
            setCopied(false);
        }
    }, [open, promptApp]);

    // Listen for generation events
    useEffect(() => {
        if (!generatedThreadId) return;

        const unsubscribe = newChatThreadManager.addListener((message: BroadcastMessage) => {
            // Only handle messages for our thread
            const threadId = (message.data as { threadId?: string; id?: string })?.threadId || (message.data as { id?: string })?.id;
            if (threadId !== generatedThreadId && (message.data as ChatMessage)?.threadId !== generatedThreadId) return;

            if (message.type === 'message_added' || message.type === 'message_updated') {
                const chatMessage = message.data as ChatMessage;
                if (chatMessage.message.role === 'assistant') {
                    setResultMessage(chatMessage);
                }
            } else if (message.type === 'thread_generating') {
                const threadData = message.data as { id: string; isGenerating: boolean };
                if (!threadData.isGenerating) {
                    setIsGenerating(false);
                }
            } else if (message.type === 'generation_error') {
                const errorData = message.data as { threadId?: string; error: string };
                setGenerationError(errorData.error || t('errors.generationError') || 'Generation failed');
                setIsGenerating(false);
            } else if (message.type === 'generation_completed') {
                setIsGenerating(false);
            }
        });

        return () => unsubscribe();
    }, [generatedThreadId, t]);

    // Handle paste at dialog level for image placeholders
    useEffect(() => {
        if (!open || !hasImagePlaceholder) return;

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
                setImageFiles(prev => [...prev, ...pastedImages]);
            }
        };

        document.addEventListener('paste', handlePaste);
        return () => document.removeEventListener('paste', handlePaste);
    }, [open, hasImagePlaceholder]);

    const handleValueChange = useCallback((name: string, value: unknown) => {
        setInputValues(prev => ({ ...prev, [name]: value }));
    }, []);

    const isValid = useMemo(() => {
        for (const placeholder of promptApp.placeholders) {
            if (placeholder.required) {
                if (placeholder.type === 'image') {
                    if (imageFiles.length === 0) {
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
    }, [promptApp.placeholders, inputValues, imageFiles]);

    const handleGenerate = useCallback(async () => {
        if (!isValid) return;

        setIsGenerating(true);
        setGenerationError(null);
        setResultMessage(null);

        try {
            // Execute the prompt app via API - this creates the thread on the server
            const executeInput: ExecutePromptAppInput = {
                inputValues,
                attachmentCount: imageFiles.length,
            };

            const result = await promptAppsApiClient.executePromptApp(promptApp.id, executeInput);
            const threadId = result.thread.id;
            setGeneratedThreadId(threadId);

            // Build message parts with text and file attachments
            const parts: (TextUIPart | FileUIPart)[] = [{ type: 'text', text: result.generatedPrompt }];

            // Convert file attachments to data URLs and add as FileUIParts
            for (const file of imageFiles) {
                const dataUrl = await fileToDataUrl(file);
                const mediaType = file.type || 'application/octet-stream';
                parts.push({
                    type: 'file',
                    mediaType: mediaType === 'application/json' || mediaType.startsWith('text/') ? 'text/plain' : mediaType,
                    url: dataUrl,
                    filename: file.name,
                } as FileUIPart);
            }

            // Add the generated prompt as a user message
            await newChatThreadManager.addMessage(threadId, {
                role: 'user',
                parts,
            });

            // Get the updated thread and trigger AI generation
            const updatedThread = await newChatThreadManager.getThread(threadId);
            const model = promptApp.model || updatedThread?.model || settings?.chat?.defaultModel;

            if (model && updatedThread) {
                const toolsForApi = promptApp.tools ? (promptApp.tools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : promptApp.tools) : undefined;

                await newChatThreadManager.generateResponse(
                    threadId,
                    model,
                    updatedThread.messages.map(msg => msg.message),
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
    }, [isValid, inputValues, imageFiles, promptApp, settings]);

    const handleStop = useCallback(async () => {
        if (!generatedThreadId) return;
        try {
            await newChatThreadManager.stopGeneration(generatedThreadId);
        } catch (error) {
            console.error('Failed to stop generation:', error);
        }
    }, [generatedThreadId]);

    const handleCopy = useCallback(async () => {
        if (!resultMessage) return;
        const text = extractTextFromParts(resultMessage.message.parts);
        await navigator.clipboard.writeText(text);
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
                                        <ImageUploader files={imageFiles} onChange={setImageFiles} t={t} />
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
                                                <span>{t('promptApps.runner.generating') || 'Generating...'}</span>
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
                                            <Response className="text-sm">{extractTextFromParts(resultMessage.message.parts)}</Response>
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
        </>
    );
}

// ============================================
// ImageUploader - Fully controlled by parent
// ============================================

interface ImageUploaderProps {
    files: File[];
    onChange: (files: File[]) => void;
    t: (key: string) => string;
}

function ImageUploader({ files, onChange, t }: ImageUploaderProps) {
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
        onChange([...files, ...newFiles]);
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
            <input ref={inputRef} type="file" accept="image/*" multiple onChange={handleInputChange} className="hidden" />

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
                    <div className="grid grid-cols-3 gap-2">
                        {files.map((file, index) => (
                            <div key={file.name + file.size + index} className="relative group aspect-square rounded-lg overflow-hidden bg-muted border">
                                {previews.get(file.name + file.size) ? (
                                    <img src={previews.get(file.name + file.size)} alt={file.name} className="w-full h-full object-cover" />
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
                                    onClick={() => handleRemove(index)}
                                >
                                    <X className="w-3 h-3" />
                                </Button>
                                <div className="absolute bottom-0 left-0 right-0 bg-black/60 px-1 py-0.5">
                                    <div className="text-[10px] text-white truncate">{file.name}</div>
                                </div>
                            </div>
                        ))}
                        {/* Add more button */}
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
                    </div>
                    <p className="text-xs text-muted-foreground text-center">
                        {t('promptApps.runner.pasteToAdd') || 'Paste from clipboard to add more images'}
                    </p>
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
