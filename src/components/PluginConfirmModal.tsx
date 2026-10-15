import { useEffect, useState, useCallback } from 'react';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';

interface PluginConfirmDialogRequest {
    requestId: string;
    message: string;
    title?: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
}

export function PluginConfirmModal() {
    const [request, setRequest] = useState<PluginConfirmDialogRequest | null>(null);

    useEffect(() => {
        const cleanupShow = window.pluginConfirmDialog?.onShow((req: PluginConfirmDialogRequest) => {
            setRequest(req);
        });
        const cleanupDismiss = window.pluginConfirmDialog?.onDismiss((requestId: string) => {
            setRequest(prev => (prev && prev.requestId === requestId ? null : prev));
        });
        return () => {
            cleanupShow?.();
            cleanupDismiss?.();
        };
    }, []);

    const handleConfirm = useCallback(() => {
        if (request) {
            window.pluginConfirmDialog?.respond(request.requestId, true);
            setRequest(null);
        }
    }, [request]);

    const handleCancel = useCallback(() => {
        if (request) {
            window.pluginConfirmDialog?.respond(request.requestId, false);
            setRequest(null);
        }
    }, [request]);

    const getConfirmButtonClass = () => {
        switch (request?.type) {
            case 'danger':
                return 'border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white';
            case 'warning':
                return 'bg-yellow-500 text-white hover:bg-yellow-600';
            default:
                return '';
        }
    };

    return (
        <AlertDialog open={!!request} onOpenChange={open => !open && handleCancel()}>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>{request?.title || i18n.t('common.confirm')}</AlertDialogTitle>
                    <AlertDialogDescription>{request?.message}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel onClick={handleCancel}>{request?.cancelLabel || i18n.t('common.cancel')}</AlertDialogCancel>
                    <AlertDialogAction onClick={handleConfirm} className={cn(getConfirmButtonClass())}>
                        {request?.confirmLabel || i18n.t('common.confirm')}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
