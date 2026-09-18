/**
 * PermissionCard — one row in the PermissionsChecklist.
 *
 * A glyph, the name, one line on why Alma wants it, and — only while it is
 * still missing — the button that opens the System Settings pane. Once
 * granted the glyph turns into a check and the row goes quiet: nothing on
 * the right, nothing to do.
 */

import type { ReactNode } from 'react';
import { Accessibility, Check, MonitorUp, Shield } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { PermissionKey } from '@/hooks/usePermissions';

const ICON_CLASS = 'size-4 stroke-[1.5]';

const PERMISSION_ICONS: Record<PermissionKey, ReactNode> = {
    accessibility: <Accessibility className={ICON_CLASS} />,
    screen_recording: <MonitorUp className={ICON_CLASS} />,
};

const DEFAULT_ICON: ReactNode = <Shield className={ICON_CLASS} />;

interface Props {
    permKey: PermissionKey;
    label: string;
    description: string;
    granted: boolean;
    actionable: boolean;
    actionLabel: string;
    onAction?: () => void;
    pendingLabel: string;
}

export function PermissionCard({ permKey, label, description, granted, actionable, actionLabel, onAction, pendingLabel }: Props) {
    const icon = PERMISSION_ICONS[permKey] ?? DEFAULT_ICON;

    return (
        <div className="flex items-start gap-3 py-4">
            <div
                className={cn(
                    'mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-md bg-muted transition-colors',
                    granted ? 'text-foreground' : 'text-muted-foreground'
                )}
            >
                {granted ? <Check className={ICON_CLASS} /> : icon}
            </div>
            <div className="min-w-0 flex-1 space-y-0.5">
                <div className="text-sm text-foreground">{label}</div>
                <div className="text-xs leading-relaxed text-muted-foreground">{description}</div>
            </div>
            {!granted && actionable && onAction && (
                <Button type="button" variant="outline" size="sm" className="shrink-0" onClick={onAction}>
                    {actionLabel}
                </Button>
            )}
            {!granted && !actionable && <span className="shrink-0 text-xs text-muted-foreground">{pendingLabel}</span>}
        </div>
    );
}
