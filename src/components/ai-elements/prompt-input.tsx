'use client';

import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import type { ChatStatus } from 'ai';
import { ImageIcon, Loader2Icon, SendIcon, SquareIcon, XIcon } from 'lucide-react';
import type { ComponentProps, HTMLAttributes, KeyboardEventHandler, ChangeEvent } from 'react';
import { Children, forwardRef, useRef } from 'react';

export type PromptInputProps = HTMLAttributes<HTMLFormElement>;

export const PromptInput = ({ className, ...props }: PromptInputProps) => (
    <form className={cn('w-full divide-y overflow-hidden rounded-xl border bg-background shadow-sm', className)} {...props} />
);

export type PromptInputTextareaProps = ComponentProps<typeof Textarea> & {
    minHeight?: number;
    maxHeight?: number;
};

export const PromptInputTextarea = forwardRef<HTMLTextAreaElement, PromptInputTextareaProps>(
    ({ onChange, className, placeholder = 'What would you like to know?', ...props }, ref) => {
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
    const newSize = (size ?? Children.count(props.children) > 1) ? 'default' : 'icon';

    return (
        <Button
            className={cn('shrink-0 gap-1.5 rounded-lg', variant === 'ghost' && 'text-muted-foreground', newSize === 'default' && 'px-3', className)}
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

export const PromptInputModelSelectTrigger = ({ className, ...props }: PromptInputModelSelectTriggerProps) => (
    <SelectTrigger
        className={cn(
            'border-none bg-transparent font-medium text-muted-foreground shadow-none transition-colors',
            'hover:bg-accent hover:text-foreground [&[aria-expanded="true"]]:bg-accent [&[aria-expanded="true"]]:text-foreground',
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

export type PromptInputImageUploadProps = {
    onImageSelect?: (file: File, dataUrl: string) => void;
    className?: string;
    disabled?: boolean;
};

export const PromptInputImageUpload = ({ onImageSelect, className, disabled }: PromptInputImageUploadProps) => {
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

    const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        if (file && file.type.startsWith('image/')) {
            try {
                const compressedDataUrl = await compressImage(file);
                onImageSelect?.(file, compressedDataUrl);
            } catch (error) {
                console.error('Error compressing image:', error);
                // Fallback to original file
                const reader = new FileReader();
                reader.onload = e => {
                    const dataUrl = e.target?.result as string;
                    onImageSelect?.(file, dataUrl);
                };
                reader.readAsDataURL(file);
            }
        }
        // Reset the input so the same file can be selected again
        event.target.value = '';
    };

    const handleClick = () => {
        fileInputRef.current?.click();
    };

    return (
        <>
            <input ref={fileInputRef} type="file" accept="image/*" onChange={handleFileChange} className="hidden" />
            <PromptInputButton
                onClick={handleClick}
                disabled={disabled}
                className={cn('text-muted-foreground hover:text-foreground', className)}
                variant="ghost"
                size="icon"
            >
                <ImageIcon className="size-4" />
            </PromptInputButton>
        </>
    );
};
