/**
 * PermissionsSettings — the Settings tab for revisiting the macOS permissions
 * (Accessibility, Screen Recording) after first launch. The same checklist as
 * onboarding, in the settings vocabulary: a card, a heading, the rows. No
 * Continue button — there is nowhere to continue to.
 */

import { Card } from '@/components/ui/card';
import { useI18n } from '@/hooks';
import { usePermissions } from '@/hooks/usePermissions';
import { PermissionsChecklist } from '@/components/permissions/PermissionsChecklist';
import type { AppSettings } from '@/types';

interface PermissionsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function PermissionsSettings(_props: PermissionsSettingsProps) {
    const { t } = useI18n();
    const { permissions, loading, requestPermission, allGranted } = usePermissions();

    return (
        <div className="space-y-6">
            <Card className="p-6">
                <div className="space-y-1">
                    <h3 className="text-lg font-medium">{t('settings.permissions.heading')}</h3>
                    <p className="text-sm text-muted-foreground">{t('settings.permissions.intro')}</p>
                    <p className="text-sm text-muted-foreground">{t('settings.permissions.local')}</p>
                </div>
                <PermissionsChecklist permissions={permissions} loading={loading} allGranted={allGranted} onRequestPermission={requestPermission} />
            </Card>
        </div>
    );
}
