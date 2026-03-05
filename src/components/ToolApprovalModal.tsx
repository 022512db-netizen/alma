import { useCallback, useEffect, useRef, useState } from 'react';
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
import { cn } from '@/lib/utils';

interface ToolApprovalDialogRequest {
    requestId: string;
    source: 'bash' | 'acp';
    title: string;
    message: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
}

interface ToolApprovalDialogResolution {
    requestId: string;
    approved: boolean;
    reason: 'approved' | 'rejected' | 'timeout' | 'no-window';
}

export function ToolApprovalModal() {
    const [queue, setQueue] = useState<ToolApprovalDialogRequest[]>([]);
    const isRespondingRef = useRef(false);
    const activeRequest = queue.length > 0 ? queue[0] : null;

    useEffect(() => {
        const cleanupShow = window.toolApprovalDialog?.onShow((request: ToolApprovalDialogRequest) => {
            setQueue(prev => [...prev, request]);
        });
        const cleanupResolved = window.toolApprovalDialog?.onResolved((resolution: ToolApprovalDialogResolution) => {
            setQueue(prev => prev.filter(item => item.requestId !== resolution.requestId));
        });
        return () => {
            cleanupShow?.();
            cleanupResolved?.();
        };
    }, []);

    const popActiveRequest = useCallback(() => {
        setQueue(prev => prev.slice(1));
    }, []);

    const respond = useCallback(
        async (approved: boolean) => {
            if (!activeRequest || isRespondingRef.current) return;
            isRespondingRef.current = true;
            try {
                await window.toolApprovalDialog?.respond(activeRequest.requestId, approved);
            } catch (error) {
                console.error('[ToolApprovalModal] Failed to send approval response:', error);
            } finally {
                isRespondingRef.current = false;
                popActiveRequest();
            }
        },
        [activeRequest, popActiveRequest]
    );

    const getConfirmButtonClass = () => {
        switch (activeRequest?.type) {
            case 'danger':
                return 'border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white';
            case 'warning':
                return 'bg-yellow-500 text-white hover:bg-yellow-600';
            default:
                return '';
        }
    };

    return (
        <AlertDialog open={!!activeRequest} onOpenChange={open => !open && void respond(false)}>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>{activeRequest?.title || 'Tool Permission Required'}</AlertDialogTitle>
                    <AlertDialogDescription className="whitespace-pre-wrap">{activeRequest?.message}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel onClick={() => void respond(false)}>{activeRequest?.cancelLabel || 'Deny'}</AlertDialogCancel>
                    <AlertDialogAction onClick={() => void respond(true)} className={cn(getConfirmButtonClass())}>
                        {activeRequest?.confirmLabel || 'Allow'}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
