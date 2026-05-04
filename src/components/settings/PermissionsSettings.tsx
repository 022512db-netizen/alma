/**
 * PermissionsSettings — thin Settings-panel wrapper around PermissionsScreen
 * so users can revisit system permissions (Accessibility, Screen Recording)
 * any time from Settings after first-launch onboarding.
 */

import { PermissionsScreen } from '@/components/permissions/PermissionsScreen';
import type { AppSettings } from '@/types';

interface PermissionsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function PermissionsSettings(_props: PermissionsSettingsProps) {
    return (
        <div className="flex h-full flex-col">
            <PermissionsScreen
                onContinue={() => {}}
                title="System Permissions"
                intro="Grant or review the macOS system permissions Alma needs to work its magic. These can be changed any time from System Settings."
                continueLabel="Done"
            />
        </div>
    );
}
