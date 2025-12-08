import { useState, useCallback, useEffect, useMemo, useRef } from 'react';
import { useSafeNavigate } from '@/hooks/useSafeNavigate';
import { Button } from '@/components/ui/button';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n, useSettings } from '@/hooks';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { promptAppsApiClient } from '@/services/promptAppsApiClient';
import { newChatThreadManager } from '@/lib/newChatThreads';
import { History, Sparkles, Upload, X, ImageIcon, FileIcon } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { PromptApp, PlaceholderConfig, ExecutePromptAppInput } from '@/types/prompt-app';
import { ExecutionHistory } from './ExecutionHistory';
import type { FileUIPart, TextUIPart } from 'ai';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';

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

function generatePrompt(template: string, values: InputValues, placeholders: PlaceholderConfig[]): string {
    let result = template;

    for (const placeholder of placeholders) {
        const value = values[placeholder.name];
        const regex = new RegExp(`\\{\\{${placeholder.name}\\}\\}`, 'g');

        let replacement = '';
        if (placeholder.type === 'checkbox') {
            replacement = value ? 'Yes' : 'No';
        } else if (value !== undefined && value !== null && value !== '') {
            replacement = String(value);
        }

        result = result.replace(regex, replacement);
    }

    return result;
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

export function PromptAppRunner({ open, onOpenChange, promptApp }: PromptAppRunnerProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { closeManager } = usePromptAppsContext();
    const navigate = useSafeNavigate();
    const [inputValues, setInputValues] = useState<InputValues>({});
    const [isGenerating, setIsGenerating] = useState(false);
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);
    const [attachments, setAttachments] = useState<File[]>([]);

    // Initialize input values when prompt app changes
    useEffect(() => {
        if (open && promptApp) {
            const initialValues: InputValues = {};
            for (const placeholder of promptApp.placeholders) {
                initialValues[placeholder.name] = getDefaultValue(placeholder);
            }
            setInputValues(initialValues);
            setAttachments([]);
        }
    }, [open, promptApp]);

    const handleValueChange = useCallback((name: string, value: unknown) => {
        setInputValues(prev => ({ ...prev, [name]: value }));
    }, []);

    const handleFileChange = useCallback(
        (name: string, files: FileList | null) => {
            if (files) {
                const fileArray = Array.from(files);
                setAttachments(prev => [...prev, ...fileArray]);
                // Store file names in input values for display
                handleValueChange(name, fileArray.map(f => f.name).join(', '));
            }
        },
        [handleValueChange]
    );

    const isValid = useMemo(() => {
        for (const placeholder of promptApp.placeholders) {
            if (placeholder.required) {
                const value = inputValues[placeholder.name];
                if (value === undefined || value === null || value === '') {
                    return false;
                }
            }
        }
        return true;
    }, [promptApp.placeholders, inputValues]);

    const generatedPrompt = useMemo(() => {
        return generatePrompt(promptApp.promptTemplate, inputValues, promptApp.placeholders);
    }, [promptApp.promptTemplate, inputValues, promptApp.placeholders]);

    const handleGenerate = useCallback(async () => {
        if (!isValid) return;

        setIsGenerating(true);
        try {
            // Execute the prompt app via API - this creates the thread on the server
            const executeInput: ExecutePromptAppInput = {
                inputValues,
                attachmentCount: attachments.length,
            };

            const result = await promptAppsApiClient.executePromptApp(promptApp.id, executeInput);

            // Use the thread created by the server (don't create a duplicate!)
            const threadId = result.thread.id;

            // Build message parts with text and file attachments
            const parts: (TextUIPart | FileUIPart)[] = [{ type: 'text', text: result.generatedPrompt }];

            // Convert file attachments to data URLs and add as FileUIParts
            for (const file of attachments) {
                const dataUrl = await fileToDataUrl(file);
                const mediaType = file.type || 'application/octet-stream';
                parts.push({
                    type: 'file',
                    mediaType: mediaType === 'application/json' || mediaType.startsWith('text/') ? 'text/plain' : mediaType,
                    url: dataUrl,
                    filename: file.name,
                } as FileUIPart);
            }

            // Add the generated prompt as a user message with attachments
            await newChatThreadManager.addMessage(threadId, {
                role: 'user',
                parts,
            });

            // Get the updated thread with the message we just added
            const updatedThread = await newChatThreadManager.getThread(threadId);

            // Determine the model to use (prompt app model > thread model > default model from settings)
            const model = promptApp.model || updatedThread?.model || settings?.chat?.defaultModel;

            // Trigger AI generation if we have a model
            if (model && updatedThread) {
                // Build tools array for API (convert ToolSelectionMode to string[])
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
                console.warn('No model available for AI generation');
            }

            // Close the dialog and navigate to the thread
            onOpenChange(false);
            if (navigate) {
                navigate(`/chat/${threadId}`);
            }
        } catch (error) {
            console.error('Failed to generate:', error);
        } finally {
            setIsGenerating(false);
        }
    }, [isValid, inputValues, attachments, promptApp, navigate, onOpenChange, settings]);

    const handleRerun = useCallback((values: Record<string, unknown>) => {
        setInputValues(values);
        setIsHistoryOpen(false);
    }, []);

    return (
        <>
            <Dialog open={open} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-lg max-h-[90vh] overflow-hidden flex flex-col">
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
                        {promptApp.placeholders.length === 0 ? (
                            <div className="text-sm text-muted-foreground text-center py-4">
                                {t('promptApps.runner.noPlaceholders') || 'This prompt app has no input fields.'}
                            </div>
                        ) : (
                            promptApp.placeholders.map(placeholder => (
                                <PlaceholderInput
                                    key={placeholder.id}
                                    placeholder={placeholder}
                                    value={inputValues[placeholder.name]}
                                    onChange={value => handleValueChange(placeholder.name, value)}
                                    onFileChange={files => handleFileChange(placeholder.name, files)}
                                    t={t}
                                />
                            ))
                        )}

                        {/* Preview */}
                        <div className="space-y-2 pt-4 border-t">
                            <div className="flex items-center gap-2">
                                <div className="text-xs font-medium text-muted-foreground uppercase tracking-wide">
                                    {t('promptApps.runner.preview') || 'Preview'}
                                </div>
                                <div className="flex-1 h-px bg-border" />
                            </div>
                            <div className="bg-muted/30 rounded-lg p-4 text-sm whitespace-pre-wrap max-h-[150px] overflow-y-auto border">
                                {generatedPrompt || (
                                    <span className="text-muted-foreground italic">
                                        {t('promptApps.runner.emptyPreview') || 'Fill in the fields above to see preview'}
                                    </span>
                                )}
                            </div>
                        </div>
                    </div>

                    <DialogFooter className="flex-shrink-0">
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            {t('common.cancel') || 'Cancel'}
                        </Button>
                        <Button onClick={handleGenerate} disabled={!isValid || isGenerating} className="gap-1">
                            <Sparkles size={16} />
                            {isGenerating ? t('promptApps.runner.generating') || 'Generating...' : t('promptApps.runner.generate') || 'Generate'}
                        </Button>
                    </DialogFooter>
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

interface PlaceholderInputProps {
    placeholder: PlaceholderConfig;
    value: unknown;
    onChange: (value: unknown) => void;
    onFileChange: (files: FileList | null) => void;
    t: (key: string) => string;
}

function PlaceholderInput({ placeholder, value, onChange, onFileChange, t }: PlaceholderInputProps) {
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

            {(placeholder.type === 'image' || placeholder.type === 'file') && (
                <FileUploadInput type={placeholder.type} accept={placeholder.accept} multiple={placeholder.multiple} onChange={onFileChange} t={t} />
            )}
        </div>
    );
}

interface FileUploadInputProps {
    type: 'image' | 'file';
    accept?: string;
    multiple?: boolean;
    onChange: (files: FileList | null) => void;
    t: (key: string) => string;
}

function FileUploadInput({ type, accept, multiple, onChange, t }: FileUploadInputProps) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [isDragging, setIsDragging] = useState(false);
    const [selectedFiles, setSelectedFiles] = useState<File[]>([]);

    const handleClick = () => {
        inputRef.current?.click();
    };

    const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
        const files = e.target.files;
        if (files && files.length > 0) {
            setSelectedFiles(Array.from(files));
            onChange(files);
        }
    };

    const handleDragOver = (e: React.DragEvent) => {
        e.preventDefault();
        setIsDragging(true);
    };

    const handleDragLeave = (e: React.DragEvent) => {
        e.preventDefault();
        setIsDragging(false);
    };

    const handleDrop = (e: React.DragEvent) => {
        e.preventDefault();
        setIsDragging(false);
        const files = e.dataTransfer.files;
        if (files && files.length > 0) {
            setSelectedFiles(Array.from(files));
            onChange(files);
            // Update the input element
            if (inputRef.current) {
                const dt = new DataTransfer();
                Array.from(files).forEach(file => dt.items.add(file));
                inputRef.current.files = dt.files;
            }
        }
    };

    const handleRemove = (index: number) => {
        const newFiles = selectedFiles.filter((_, i) => i !== index);
        setSelectedFiles(newFiles);
        if (inputRef.current) {
            const dt = new DataTransfer();
            newFiles.forEach(file => dt.items.add(file));
            inputRef.current.files = dt.files;
            onChange(dt.files.length > 0 ? dt.files : null);
        }
    };

    const Icon = type === 'image' ? ImageIcon : FileIcon;

    return (
        <div className="space-y-2">
            <input
                ref={inputRef}
                type="file"
                accept={accept || (type === 'image' ? 'image/*' : '*/*')}
                multiple={multiple}
                onChange={handleChange}
                className="hidden"
            />

            {selectedFiles.length === 0 ? (
                <div
                    onClick={handleClick}
                    onDragOver={handleDragOver}
                    onDragLeave={handleDragLeave}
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
                        {type === 'image' ? 'PNG, JPG, GIF, WebP' : t('promptApps.runner.anyFile') || 'Any file type'}
                    </div>
                </div>
            ) : (
                <div className="space-y-2">
                    {selectedFiles.map((file, index) => (
                        <div key={index} className="flex items-center gap-2 p-2 rounded-md bg-muted/50 group">
                            <div className="w-8 h-8 rounded bg-muted flex items-center justify-center shrink-0">
                                <Icon className="w-4 h-4 text-muted-foreground" />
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
