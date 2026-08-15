import { memo } from 'react';
import i18n from '@/lib/i18n';
import { AlertTriangle, ExternalLink } from 'lucide-react';
import { Button } from '@/components/ui/button';
import type { GitHubStatus } from '@/types/github';

interface GitHubStatusWarningProps {
    status: GitHubStatus;
}

export const GitHubStatusWarning = memo(function GitHubStatusWarning({ status }: GitHubStatusWarningProps) {
    if (status.isInstalled && status.isAuthenticated) {
        return null;
    }

    const openGitHubCLIDocs = () => {
        window.open('https://cli.github.com/', '_blank');
    };

    if (!status.isInstalled) {
        return (
            <div className="mx-3 my-2 p-3 rounded-md border border-destructive/30 bg-destructive/10">
                <div className="flex items-center gap-2">
                    <AlertTriangle className="size-4 text-destructive" />
                    <div className="flex-1 flex items-center justify-between gap-2">
                        <span className="text-xs text-destructive">{i18n.t('artifactsUi.ghNotInstalled')}</span>
                        <Button variant="outline" size="sm" className="h-6 text-xs" onClick={openGitHubCLIDocs}>
                            <ExternalLink className="size-3 mr-1" />
                            {i18n.t('artifactsUi.install')}
                        </Button>
                    </div>
                </div>
            </div>
        );
    }

    if (!status.isAuthenticated) {
        return (
            <div className="mx-3 my-2 p-3 rounded-md border border-destructive/30 bg-destructive/10">
                <div className="flex items-center gap-2">
                    <AlertTriangle className="size-4 text-destructive" />
                    <div className="flex flex-col gap-1.5">
                        <span className="text-xs text-destructive">{i18n.t('artifactsUi.ghNotAuthed')}</span>
                        <code className="text-xs bg-muted px-1.5 py-0.5 rounded">gh auth login</code>
                    </div>
                </div>
            </div>
        );
    }

    return null;
});
