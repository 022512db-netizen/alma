import { useEffect, useState, useRef, useCallback } from 'react';
import i18n from '@/lib/i18n';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

interface PluginInputBoxRequest {
    requestId: string;
    title?: string;
    prompt?: string;
    placeholder?: string;
    value?: string;
    password?: boolean;
}

export function PluginInputBoxModal() {
    const [request, setRequest] = useState<PluginInputBoxRequest | null>(null);
    const [value, setValue] = useState('');
    const inputRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        const cleanupShow = window.pluginInputBox?.onShow((req: PluginInputBoxRequest) => {
            // Show modal regardless of focus - user will interact with the visible window
            setRequest(req);
            setValue(req.value || '');
        });
        const cleanupDismiss = window.pluginInputBox?.onDismiss((requestId: string) => {
            setRequest(prev => {
                if (prev && prev.requestId === requestId) {
                    setValue('');
                    return null;
                }
                return prev;
            });
        });
        return () => {
            cleanupShow?.();
            cleanupDismiss?.();
        };
    }, []);

    // Focus input when modal opens
    useEffect(() => {
        if (request && inputRef.current) {
            setTimeout(() => {
                inputRef.current?.focus();
                inputRef.current?.select();
            }, 50);
        }
    }, [request]);

    const handleSubmit = useCallback(() => {
        if (request) {
            window.pluginInputBox?.respond(request.requestId, value);
            setRequest(null);
            setValue('');
        }
    }, [request, value]);

    const handleCancel = useCallback(() => {
        if (request) {
            window.pluginInputBox?.respond(request.requestId, null);
            setRequest(null);
            setValue('');
        }
    }, [request]);

    const handleKeyDown = useCallback(
        (e: React.KeyboardEvent) => {
            if (e.key === 'Enter') {
                e.preventDefault();
                handleSubmit();
            }
        },
        [handleSubmit]
    );

    return (
        <Dialog open={!!request} onOpenChange={open => !open && handleCancel()}>
            <DialogContent className="sm:max-w-md">
                <DialogHeader>
                    <DialogTitle>{request?.title || i18n.t('common.input')}</DialogTitle>
                    {request?.prompt && <DialogDescription>{request.prompt}</DialogDescription>}
                </DialogHeader>
                <div className="py-2">
                    <Input
                        ref={inputRef}
                        type={request?.password ? 'password' : 'text'}
                        value={value}
                        onChange={e => setValue(e.target.value)}
                        onKeyDown={handleKeyDown}
                        placeholder={request?.placeholder}
                        className="w-full"
                        autoFocus
                    />
                </div>
                <DialogFooter className="flex-row justify-end gap-2 sm:gap-2">
                    <Button variant="ghost" onClick={handleCancel}>
                        {i18n.t('common.cancel')}
                    </Button>
                    <Button onClick={handleSubmit}>{i18n.t('common.submit')}</Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
