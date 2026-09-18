/**
 * PermissionsChecklist — the permission rows, one under another, and a single
 * quiet line once everything required is granted. A toast fires once at that
 * moment too, for a user who flipped the switch in System Settings and is
 * looking at another window.
 */

import { useEffect, useRef } from 'react';
import { Check } from 'lucide-react';
import { toast } from 'sonner';
import { useI18n } from '@/hooks';
import type { PermissionItem, PlatformPermissions } from '@/hooks/usePermissions';
import { PermissionCard } from './PermissionCard';

interface Props {
    permissions: PlatformPermissions | null;
    loading: boolean;
    allGranted: boolean;
    onRequestPermission: (item: PermissionItem) => void;
}

export function PermissionsChecklist({ permissions, loading, allGranted, onRequestPermission }: Props) {
    const { t } = useI18n();
    const hasItems = (permissions?.items ?? []).length > 0;
    const toastFired = useRef(false);

    useEffect(() => {
        if (toastFired.current || !permissions || !hasItems) return;
        const allRequiredGranted = permissions.items.filter(i => i.required).every(i => i.granted);
        if (allRequiredGranted) {
            toastFired.current = true;
            toast(t('settings.permissions.toastTitle'), { description: t('settings.permissions.toastDesc'), duration: 6000 });
        }
    }, [permissions, hasItems, t]);

    if (!permissions) {
        return <p className="py-4 text-sm text-muted-foreground">{loading ? t('settings.permissions.checking') : t('settings.permissions.unknown')}</p>;
    }

    if (!hasItems) {
        return (
            <p className="py-4 text-sm text-muted-foreground">{t('settings.permissions.noneRequired', { platform: displayPlatform(permissions.platform) })}</p>
        );
    }

    return (
        <div>
            <div className="divide-y divide-border/60">
                {permissions.items.map(item => (
                    <PermissionCard
                        key={item.key}
                        permKey={item.key}
                        label={t(`settings.permissions.items.${item.key}.label`, { defaultValue: item.label })}
                        description={t(`settings.permissions.items.${item.key}.description`, { defaultValue: item.description })}
                        granted={item.granted}
                        actionable={item.actionable}
                        actionLabel={t('settings.permissions.grant')}
                        pendingLabel={t('settings.permissions.pending')}
                        onAction={() => onRequestPermission(item)}
                    />
                ))}
            </div>
            {allGranted && (
                <p className="flex items-center gap-2 border-t border-border/60 pt-4 text-sm text-muted-foreground">
                    <Check className="size-4" />
                    {t('settings.permissions.allSet')}
                </p>
            )}
        </div>
    );
}

function displayPlatform(p: string): string {
    if (p === 'darwin') return 'macOS';
    if (p === 'win32') return 'Windows';
    if (p === 'linux') return 'Linux';
    return p;
}
