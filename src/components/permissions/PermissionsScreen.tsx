/**
 * PermissionsScreen — the first-launch step that shows the permission
 * checklist with a heading, an intro, the local-processing line, and a
 * Back/Continue footer.
 *
 * Self-contained: it pulls live permissions from the usePermissions hook and
 * exposes only onBack / onContinue. Continue is enabled whatever the state —
 * the screen is always reachable from Settings, and holding the app hostage
 * until everything is granted is a hostile pattern.
 */

import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { usePermissions } from '@/hooks/usePermissions';
import { PermissionsChecklist } from './PermissionsChecklist';

interface Props {
    /** Continue button handler. The screen never blocks on permission state. */
    onContinue: () => void;
    /** Optional Back button — hidden when not provided. */
    onBack?: () => void;
}

export function PermissionsScreen({ onContinue, onBack }: Props) {
    const { t } = useI18n();
    const { permissions, loading, requestPermission, allGranted } = usePermissions();

    return (
        <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
                <div className="mx-auto flex w-full max-w-lg flex-col gap-6 pt-10 pb-4">
                    <div className="space-y-3">
                        <h3 className="text-2xl font-medium text-foreground">{t('settings.permissions.heading')}</h3>
                        <p className="text-sm leading-relaxed text-muted-foreground">{t('settings.permissions.onboardingIntro')}</p>
                        <p className="text-sm leading-relaxed text-muted-foreground">{t('settings.permissions.local')}</p>
                    </div>

                    <PermissionsChecklist permissions={permissions} loading={loading} allGranted={allGranted} onRequestPermission={requestPermission} />
                </div>
            </div>

            <div className="flex shrink-0 items-center justify-between bg-background pt-4 pb-2">
                {onBack ? (
                    <Button type="button" variant="ghost" onClick={onBack}>
                        {t('settings.permissions.back')}
                    </Button>
                ) : (
                    <span />
                )}
                <Button type="button" onClick={onContinue}>
                    {t('settings.permissions.continue')}
                </Button>
            </div>
        </div>
    );
}
