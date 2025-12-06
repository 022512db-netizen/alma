'use client';

import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import type { ChatStatus } from 'ai';
import { CheckIcon, ChevronDownIcon, ImageIcon, Loader2Icon, PaperclipIcon, SendIcon, SquareIcon, XIcon } from 'lucide-react';
import type { ComponentProps, HTMLAttributes, KeyboardEventHandler, ChangeEvent } from 'react';
import { Children, forwardRef, useMemo, useRef, useState } from 'react';

export type PromptInputProps = HTMLAttributes<HTMLFormElement>;

export const PromptInput = ({ className, ...props }: PromptInputProps) => (
    <form className={cn('relative w-full divide-y overflow-hidden rounded-xl border bg-background shadow-sm', className)} {...props} />
);

export type PromptInputTextareaProps = ComponentProps<typeof Textarea> & {
    minHeight?: number;
    maxHeight?: number;
    onImagePaste?: (file: File, dataUrl: string) => void;
};

export const PromptInputTextarea = forwardRef<HTMLTextAreaElement, PromptInputTextareaProps>(
    ({ onChange, className, placeholder = 'What would you like to know?', onImagePaste, ...props }, ref) => {
        const handleKeyDown: KeyboardEventHandler<HTMLTextAreaElement> = e => {
            if (e.key === 'Enter') {
                // Don't submit if IME composition is in progress
                if (e.nativeEvent.isComposing) {
                    return;
                }

                if (e.shiftKey) {
                    // Allow newline
                    return;
                }

                // Submit on Enter (without Shift)
                e.preventDefault();
                const form = e.currentTarget.form;
                if (form) {
                    form.requestSubmit();
                }
            }
        };

        const handlePaste = async (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
            const items = e.clipboardData?.items;
            if (!items || !onImagePaste) return;

            for (let i = 0; i < items.length; i++) {
                const item = items[i];
                if (item.type.startsWith('image/')) {
                    e.preventDefault();
                    const file = item.getAsFile();
                    if (file) {
                        const reader = new FileReader();
                        reader.onload = event => {
                            const dataUrl = event.target?.result as string;
                            onImagePaste(file, dataUrl);
                        };
                        reader.readAsDataURL(file);
                    }
                    break;
                }
            }
        };

        return (
            <Textarea
                ref={ref}
                className={cn(
                    'w-full resize-none rounded-none border-none p-3 shadow-none outline-none ring-0',
                    'field-sizing-content max-h-[6lh] bg-transparent dark:bg-transparent',
                    'focus-visible:ring-0',
                    className
                )}
                name="message"
                onChange={e => {
                    onChange?.(e);
                }}
                onKeyDown={handleKeyDown}
                onPaste={handlePaste}
                placeholder={placeholder}
                {...props}
            />
        );
    }
);

export type PromptInputToolbarProps = HTMLAttributes<HTMLDivElement>;

export const PromptInputToolbar = ({ className, ...props }: PromptInputToolbarProps) => (
    <div className={cn('flex items-center justify-between p-1', className)} {...props} />
);

export type PromptInputToolsProps = HTMLAttributes<HTMLDivElement>;

export const PromptInputTools = ({ className, ...props }: PromptInputToolsProps) => (
    <div className={cn('flex items-center gap-1', '[&_button:first-child]:rounded-bl-xl', className)} {...props} />
);

export type PromptInputButtonProps = ComponentProps<typeof Button>;

export const PromptInputButton = ({ variant = 'ghost', className, size, ...props }: PromptInputButtonProps) => {
    const newSize = size ?? (Children.count(props.children) > 1 ? 'default' : 'icon');

    return (
        <Button
            className={cn(
                'shrink-0 gap-1.5 rounded-lg',
                variant === 'ghost' && 'text-muted-foreground',
                newSize === 'icon' && 'h-9 w-9 p-1.5',
                newSize === 'default' && 'px-3',
                className
            )}
            size={newSize}
            type="button"
            variant={variant}
            {...props}
        />
    );
};

export type PromptInputSubmitProps = ComponentProps<typeof Button> & {
    status?: ChatStatus;
};

export const PromptInputSubmit = ({ className, variant = 'default', size = 'icon', status, children, ...props }: PromptInputSubmitProps) => {
    let Icon = <SendIcon className="size-4" />;

    if (status === 'submitted') {
        Icon = <Loader2Icon className="size-4 animate-spin" />;
    } else if (status === 'streaming') {
        Icon = <SquareIcon className="size-4" />;
    } else if (status === 'error') {
        Icon = <XIcon className="size-4" />;
    }

    return (
        <Button className={cn('gap-1.5 rounded-lg', className)} size={size} type="submit" variant={variant} {...props}>
            {children ?? Icon}
        </Button>
    );
};

export type PromptInputModelSelectProps = ComponentProps<typeof Select>;

export const PromptInputModelSelect = (props: PromptInputModelSelectProps) => <Select {...props} />;

export type PromptInputModelSelectTriggerProps = ComponentProps<typeof SelectTrigger>;

export const PromptInputModelSelectTrigger = ({ className, size = 'sm', ...props }: PromptInputModelSelectTriggerProps) => (
    <SelectTrigger
        size={size}
        className={cn(
            'border-none !bg-transparent font-medium !text-muted-foreground shadow-none transition-colors dark:text-foreground',
            'hover:!bg-black/[0.03] dark:hover:!bg-primary/25 hover:!text-foreground dark:hover:text-foreground',
            '!px-2.5 !py-0.25 !text-xs',
            className
        )}
        {...props}
    />
);

export type PromptInputModelSelectContentProps = ComponentProps<typeof SelectContent>;

export const PromptInputModelSelectContent = ({ className, ...props }: PromptInputModelSelectContentProps) => (
    <SelectContent className={cn(className)} {...props} />
);

export type PromptInputModelSelectItemProps = ComponentProps<typeof SelectItem>;

export const PromptInputModelSelectItem = ({ className, ...props }: PromptInputModelSelectItemProps) => <SelectItem className={cn(className)} {...props} />;

export type PromptInputModelSelectValueProps = ComponentProps<typeof SelectValue>;

export const PromptInputModelSelectValue = ({ className, ...props }: PromptInputModelSelectValueProps) => <SelectValue className={cn(className)} {...props} />;

// Model Combobox - searchable model selector
export type ProviderType = 'openai' | 'anthropic' | 'google' | 'openrouter' | 'deepseek' | 'custom';

export type ModelOption = {
    value: string;
    label: string;
    providerName?: string;
    providerType?: ProviderType;
};

// Get provider logo URL from models.dev
const getProviderLogoUrl = (providerType?: ProviderType): string | null => {
    if (!providerType) return null;
    // models.dev uses provider type names as logo filenames
    const logoMap: Record<ProviderType, string> = {
        openai: 'openai',
        anthropic: 'anthropic',
        google: 'google',
        openrouter: 'openrouter',
        deepseek: 'deepseek',
        custom: 'custom',
    };
    const logoName = logoMap[providerType];
    return `https://models.dev/logos/${logoName}.svg`;
};

// Provider logo component
const ProviderLogo = ({ providerType, className }: { providerType?: ProviderType; className?: string }) => {
    const logoUrl = getProviderLogoUrl(providerType);
    if (!logoUrl) return null;
    return <img src={logoUrl} alt="" className={cn('size-4 shrink-0 opacity-45 dark:invert dark:opacity-55', className)} />;
};

export type PromptInputModelComboboxProps = {
    value?: string;
    onValueChange?: (value: string) => void;
    models: ModelOption[];
    placeholder?: string;
    searchPlaceholder?: string;
    emptyText?: string;
    className?: string;
    disabled?: boolean;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
};

// Group models by provider
type GroupedModels = {
    providerName: string;
    providerType?: ProviderType;
    models: ModelOption[];
};

export const PromptInputModelCombobox = ({
    value,
    onValueChange,
    models,
    placeholder = 'Select model...',
    searchPlaceholder = 'Search models...',
    emptyText = 'No model found.',
    className,
    disabled,
    open: controlledOpen,
    onOpenChange,
}: PromptInputModelComboboxProps) => {
    const [internalOpen, setInternalOpen] = useState(false);

    const isControlled = controlledOpen !== undefined;
    const open = isControlled ? controlledOpen : internalOpen;
    const setOpen = (newOpen: boolean) => {
        if (!isControlled) {
            setInternalOpen(newOpen);
        }
        onOpenChange?.(newOpen);
    };

    const selectedModel = models.find(model => model.value === value);

    // Group models by provider, with selected provider/model first
    const groupedModels = useMemo(() => {
        const groups: GroupedModels[] = [];
        const seenProviders = new Set<string>();
        const selectedProviderName = selectedModel?.providerName;

        for (const model of models) {
            const providerKey = model.providerName || 'Unknown';
            if (!seenProviders.has(providerKey)) {
                seenProviders.add(providerKey);
                groups.push({
                    providerName: providerKey,
                    providerType: model.providerType,
                    models: [],
                });
            }
            const group = groups.find(g => g.providerName === providerKey);
            if (group) {
                group.models.push(model);
            }
        }

        // Sort: selected provider first, then sort models within each group (selected model first)
        groups.sort((a, b) => {
            if (a.providerName === selectedProviderName) return -1;
            if (b.providerName === selectedProviderName) return 1;
            return 0;
        });

        // Sort models within each group: selected model first
        for (const group of groups) {
            group.models.sort((a, b) => {
                if (a.value === value) return -1;
                if (b.value === value) return 1;
                return 0;
            });
        }

        return groups;
    }, [models, selectedModel?.providerName, value]);

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button
                    variant="ghost"
                    role="combobox"
                    aria-expanded={open}
                    disabled={disabled}
                    className={cn(
                        'border-none !bg-transparent font-medium !text-muted-foreground shadow-none transition-colors dark:text-foreground',
                        'hover:!bg-black/[0.03] dark:hover:!bg-primary/25 hover:!text-foreground dark:hover:text-foreground',
                        '!px-2.5 !text-xs !h-9 justify-between gap-1.5',
                        className
                    )}
                >
                    <ProviderLogo providerType={selectedModel?.providerType} />
                    <span className="truncate max-w-[200px]">{selectedModel?.label || placeholder}</span>
                    <ChevronDownIcon className="h-3 w-3 shrink-0 opacity-50" />
                </Button>
            </PopoverTrigger>
            <PopoverContent className="w-[300px] p-0" align="start">
                <Command>
                    <CommandInput placeholder={searchPlaceholder} />
                    <CommandList>
                        <CommandEmpty>{emptyText}</CommandEmpty>
                        {groupedModels.map(group => (
                            <CommandGroup
                                key={group.providerName}
                                heading={
                                    <span className="inline-flex items-center gap-1.5 -ml-0.5">
                                        <ProviderLogo providerType={group.providerType} className="size-4" />
                                        <span>{group.providerName}</span>
                                    </span>
                                }
                            >
                                {group.models.map(model => (
                                    <CommandItem
                                        key={model.value}
                                        value={model.value}
                                        keywords={[model.label, model.providerName || '']}
                                        onSelect={() => {
                                            onValueChange?.(model.value);
                                            setOpen(false);
                                        }}
                                        className="gap-2"
                                    >
                                        <CheckIcon className={cn('h-4 w-4 shrink-0', value === model.value ? 'opacity-100' : 'opacity-0')} />
                                        <span className="truncate">{model.label}</span>
                                    </CommandItem>
                                ))}
                            </CommandGroup>
                        ))}
                    </CommandList>
                </Command>
            </PopoverContent>
        </Popover>
    );
};

export type PromptInputFileUploadProps = {
    onFileSelect?: (file: File, dataUrl?: string, mediaType?: string) => void;
    className?: string;
    disabled?: boolean;
    accept?: string;
    maxSizeInMB?: number;
};

// Legacy alias for backward compatibility
export type PromptInputImageUploadProps = {
    onImageSelect?: (file: File, dataUrl: string) => void;
    className?: string;
    disabled?: boolean;
};

// General file upload component
export const PromptInputFileUpload = ({ onFileSelect, className, disabled, accept = '*/*', maxSizeInMB = 10 }: PromptInputFileUploadProps) => {
    const fileInputRef = useRef<HTMLInputElement>(null);

    const compressImage = (file: File, maxWidth = 1024, maxHeight = 1024, quality = 0.8): Promise<string> => {
        return new Promise(resolve => {
            const canvas = document.createElement('canvas');
            const ctx = canvas.getContext('2d');
            const img = new Image();

            img.onload = () => {
                // Calculate new dimensions
                let { width, height } = img;
                if (width > maxWidth) {
                    height = (height * maxWidth) / width;
                    width = maxWidth;
                }
                if (height > maxHeight) {
                    width = (width * maxHeight) / height;
                    height = maxHeight;
                }

                canvas.width = width;
                canvas.height = height;

                // Draw and compress
                ctx?.drawImage(img, 0, 0, width, height);
                const compressedDataUrl = canvas.toDataURL('image/jpeg', quality);
                resolve(compressedDataUrl);
            };

            img.src = URL.createObjectURL(file);
        });
    };

    const readFileAsDataUrl = (file: File): Promise<string> => {
        return new Promise((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = e => resolve(e.target?.result as string);
            reader.onerror = reject;
            reader.readAsDataURL(file);
        });
    };

    const readFileAsText = (file: File): Promise<string> => {
        return new Promise((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = e => resolve((e.target?.result as string) ?? '');
            reader.onerror = reject;
            reader.readAsText(file);
        });
    };

    const getFileMediaType = (file: File): string => {
        // Return the actual MIME type for AI SDK compatibility
        if (file.type) {
            return file.type;
        }

        // Fallback based on file extension
        const ext = file.name.toLowerCase().split('.').pop();
        switch (ext) {
            case 'txt':
                return 'text/plain';
            case 'md':
                return 'text/markdown';
            case 'json':
                return 'application/json';
            case 'csv':
                return 'text/csv';
            case 'pdf':
                return 'application/pdf';
            case 'doc':
                return 'application/msword';
            case 'docx':
                return 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';
            default:
                return 'application/octet-stream';
        }
    };

    const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        if (!file) return;

        // Check file size
        const maxSizeInBytes = maxSizeInMB * 1024 * 1024;
        if (file.size > maxSizeInBytes) {
            alert(`File size exceeds ${maxSizeInMB}MB limit`);
            event.target.value = '';
            return;
        }

        try {
            let dataUrl: string | undefined;
            const mediaType = getFileMediaType(file);

            if (file.type.startsWith('image/')) {
                // Compress images
                dataUrl = await compressImage(file);
            } else if (file.type.startsWith('text/') || file.type === 'application/json' || file.name.match(/\.(md|txt|csv|json)$/i)) {
                // For text files, read as text and create percent-encoded data URL (not base64)
                const text = await readFileAsText(file);
                const mt = mediaType.startsWith('text/') || mediaType === 'application/json' ? mediaType : 'text/plain';
                dataUrl = `data:${mt};charset=utf-8,${encodeURIComponent(text)}`;
            } else {
                // For other files (PDF, etc.), create data URL
                dataUrl = await readFileAsDataUrl(file);
            }

            onFileSelect?.(file, dataUrl, mediaType);
        } catch (error) {
            console.error('Error processing file:', error);
            // Fallback without data URL
            onFileSelect?.(file, undefined, getFileMediaType(file));
        }

        // Reset the input so the same file can be selected again
        event.target.value = '';
    };

    const handleClick = () => {
        fileInputRef.current?.click();
    };

    const isImageOnly = accept === 'image/*';

    return (
        <>
            <input ref={fileInputRef} type="file" accept={accept} onChange={handleFileChange} className="hidden" />
            <PromptInputButton
                onClick={handleClick}
                disabled={disabled}
                className={cn('text-muted-foreground hover:text-foreground', className)}
                variant="ghost"
                size="sm"
                title={isImageOnly ? 'Upload Image' : 'Upload File'}
            >
                {isImageOnly ? <ImageIcon className="size-4" /> : <PaperclipIcon className="size-4" />}
            </PromptInputButton>
        </>
    );
};

// Legacy component for backward compatibility
export const PromptInputImageUpload = ({ onImageSelect, className, disabled }: PromptInputImageUploadProps) => {
    return (
        <PromptInputFileUpload
            onFileSelect={(file, dataUrl) => {
                if (file.type.startsWith('image/') && dataUrl) {
                    onImageSelect?.(file, dataUrl);
                }
            }}
            className={className}
            disabled={disabled}
            accept="image/*"
            maxSizeInMB={10}
        />
    );
};
