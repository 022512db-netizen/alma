import { useState, useCallback, useEffect, useMemo } from 'react';
import { useSafeNavigate } from '@/hooks/useSafeNavigate';
import { Button } from '@/components/ui/button';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n } from '@/hooks';
import { promptAppsApiClient } from '@/services/promptAppsApiClient';
import { newChatThreadManager } from '@/lib/newChatThreads';
import { History, Sparkles } from 'lucide-react';
import type { PromptApp, PlaceholderConfig, ExecutePromptAppInput } from '@/types/prompt-app';
import { ExecutionHistory } from './ExecutionHistory';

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

export function PromptAppRunner({ open, onOpenChange, promptApp }: PromptAppRunnerProps) {
    const { t } = useI18n();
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
            // Execute the prompt app via API
            const executeInput: ExecutePromptAppInput = {
                inputValues,
                attachmentCount: attachments.length,
            };

            const result = await promptAppsApiClient.executePromptApp(promptApp.id, executeInput);

            // Create a new thread with the generated prompt
            const thread = await newChatThreadManager.createThread(promptApp.name, promptApp.model || undefined);

            // Add the generated prompt as a user message
            await newChatThreadManager.addMessage(thread.id, {
                role: 'user',
                parts: [{ type: 'text', text: result.generatedPrompt }],
            });

            // Close the dialog and navigate to the new thread if in router context
            onOpenChange(false);
            if (navigate) {
                navigate(`/chat/${thread.id}`);
            }
        } catch (error) {
            console.error('Failed to generate:', error);
        } finally {
            setIsGenerating(false);
        }
    }, [isValid, inputValues, attachments, promptApp, navigate, onOpenChange]);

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
                                title={t('promptApps.history') || 'History'}
                            >
                                <History size={16} />
                            </Button>
                        </DialogTitle>
                        {promptApp.description && <DialogDescription>{promptApp.description}</DialogDescription>}
                    </DialogHeader>

                    <div className="flex-1 overflow-y-auto space-y-4 p-1">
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
                        <div className="space-y-2 pt-2 border-t">
                            <Label className="text-xs text-muted-foreground">{t('promptApps.runner.preview') || 'Preview'}</Label>
                            <div className="bg-muted/50 rounded-md p-3 text-sm whitespace-pre-wrap max-h-[150px] overflow-y-auto font-mono">
                                {generatedPrompt || <span className="text-muted-foreground italic">Empty</span>}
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

            <ExecutionHistory open={isHistoryOpen} onOpenChange={setIsHistoryOpen} promptApp={promptApp} onRerun={handleRerun} />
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
                <div className="space-y-2">
                    <Input
                        type="file"
                        accept={placeholder.accept || (placeholder.type === 'image' ? 'image/*' : '*/*')}
                        multiple={placeholder.multiple}
                        onChange={e => onFileChange(e.target.files)}
                        className="cursor-pointer"
                    />
                    {value !== undefined && value !== '' && (
                        <div className="text-xs text-muted-foreground">
                            {t('promptApps.runner.selectedFiles') || 'Selected'}: {String(value)}
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}
