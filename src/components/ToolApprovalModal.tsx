import { useCallback, useRef } from 'react';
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
import { usePendingToolApprovals } from '@/hooks/usePendingToolApprovals';

export function ToolApprovalModal() {
    const pendingApprovals = usePendingToolApprovals();
    const isRespondingRef = useRef(false);
    const activeRequest = pendingApprovals[0] || null;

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
            }
        },
        [activeRequest]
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
                    <AlertDialogTitle>{activeRequest?.title || i18n.t('chat.toolPermission.toolPermissionRequired')}</AlertDialogTitle>
                    <AlertDialogDescription className="whitespace-pre-wrap">{activeRequest?.message}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel onClick={() => void respond(false)}>
                        {activeRequest?.cancelLabel || i18n.t('chat.toolPermission.deny')}
                    </AlertDialogCancel>
                    <AlertDialogAction onClick={() => void respond(true)} className={cn(getConfirmButtonClass())}>
                        {activeRequest?.confirmLabel || i18n.t('chat.toolPermission.allow')}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
