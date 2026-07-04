import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useMCPOAuth, useI18n } from '@/hooks';
import { Shield, ShieldCheck, ShieldAlert, ShieldX, Loader2, LogIn } from 'lucide-react';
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
import { useState } from 'react';

interface MCPOAuthBadgeProps {
    serverId: string;
    serverName: string;
    serverUrl: string;
    showRevokeButton?: boolean;
    /**
     * True when the server config already carries a static auth header (e.g. a
     * personal access token in "Authorization: Bearer ..."). In that case OAuth
     * is redundant — hide the Authorize/error/reauth states so users aren't
     * pushed into an OAuth flow the server may not even support (GitHub's MCP
     * server has no dynamic client registration, so it always fails).
     */
    hasStaticAuthHeader?: boolean;
}

export function MCPOAuthBadge({ serverId, serverName, serverUrl, showRevokeButton = false, hasStaticAuthHeader = false }: MCPOAuthBadgeProps) {
    const { t } = useI18n();
    const { status, isLoading, isAuthorizing, startAuth, revokeAuth, error } = useMCPOAuth(serverId, serverUrl);
    const [showRevokeConfirm, setShowRevokeConfirm] = useState(false);
    const [isRevoking, setIsRevoking] = useState(false);

    const handleRevoke = async () => {
        setIsRevoking(true);
        try {
            await revokeAuth();
        } finally {
            setIsRevoking(false);
            setShowRevokeConfirm(false);
        }
    };

    // Server authenticates via a configured header token; only surface the badge
    // if an OAuth token actually exists (legacy), otherwise stay out of the way.
    if (hasStaticAuthHeader && !status?.isAuthorized) {
        return null;
    }

    if (isLoading) {
        return (
            <Badge variant="outline" className="text-muted-foreground">
                <Loader2 size={12} className="mr-1 animate-spin" />
                {t('settings.mcp.oauth.checking')}
            </Badge>
        );
    }

    if (isAuthorizing) {
        return (
            <Badge variant="secondary">
                <Loader2 size={12} className="mr-1 animate-spin" />
                {t('settings.mcp.oauth.authorizing')}
            </Badge>
        );
    }

    // Error state
    if (error) {
        return (
            <div className="flex items-center gap-1">
                <Tooltip>
                    <TooltipTrigger asChild>
                        <Badge variant="destructive">
                            <ShieldX size={12} className="mr-1" />
                            {t('settings.mcp.oauth.error')}
                        </Badge>
                    </TooltipTrigger>
                    <TooltipContent>
                        <p>{typeof error === 'string' ? error : error.message}</p>
                    </TooltipContent>
                </Tooltip>
                <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={startAuth}>
                    <LogIn size={12} className="mr-1" />
                    {t('settings.mcp.oauth.retry')}
                </Button>
            </div>
        );
    }

    // Authorized state
    if (status?.isAuthorized && !status.needsReauth) {
        const expiresText = status.expiresAt ? new Date(status.expiresAt).toLocaleString() : undefined;

        return (
            <div className="flex items-center gap-1">
                <Tooltip>
                    <TooltipTrigger asChild>
                        <Badge variant="outline" className="text-emerald-600/80 border-emerald-600/30">
                            <ShieldCheck size={12} className="mr-1" />
                            {t('settings.mcp.oauth.authorized')}
                        </Badge>
                    </TooltipTrigger>
                    <TooltipContent>
                        <div className="space-y-1">
                            <p>{t('settings.mcp.oauth.authorizedHint')}</p>
                            {expiresText && <p className="text-xs text-muted-foreground">{t('settings.mcp.oauth.expiresAt', { date: expiresText })}</p>}
                            {status.scope && (
                                <p className="text-xs text-muted-foreground">
                                    {t('settings.mcp.oauth.scope')}: {status.scope}
                                </p>
                            )}
                        </div>
                    </TooltipContent>
                </Tooltip>
                {showRevokeButton && (
                    <Button variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => setShowRevokeConfirm(true)}>
                        {t('settings.mcp.oauth.revoke')}
                    </Button>
                )}
                <AlertDialog open={showRevokeConfirm} onOpenChange={setShowRevokeConfirm}>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>{t('settings.mcp.oauth.revokeConfirmTitle')}</AlertDialogTitle>
                            <AlertDialogDescription>{t('settings.mcp.oauth.revokeConfirmDesc', { name: serverName })}</AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel disabled={isRevoking}>{t('common.cancel')}</AlertDialogCancel>
                            <AlertDialogAction
                                onClick={handleRevoke}
                                disabled={isRevoking}
                                className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            >
                                {isRevoking && <Loader2 size={16} className="mr-2 animate-spin" />}
                                {t('settings.mcp.oauth.revoke')}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </div>
        );
    }

    // Needs re-authorization
    if (status?.needsReauth) {
        return (
            <div className="flex items-center gap-1">
                <Tooltip>
                    <TooltipTrigger asChild>
                        <Badge variant="outline" className="text-amber-600/80 border-amber-600/30">
                            <ShieldAlert size={12} className="mr-1" />
                            {t('settings.mcp.oauth.needsReauth')}
                        </Badge>
                    </TooltipTrigger>
                    <TooltipContent>
                        <p>{t('settings.mcp.oauth.needsReauthHint')}</p>
                    </TooltipContent>
                </Tooltip>
                <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={startAuth}>
                    <LogIn size={12} className="mr-1" />
                    {t('settings.mcp.oauth.reauthorize')}
                </Button>
            </div>
        );
    }

    // Not authorized - show authorize button
    return (
        <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={startAuth}>
            <Shield size={12} className="mr-1" />
            {t('settings.mcp.oauth.authorize')}
        </Button>
    );
}
