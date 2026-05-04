/**
 * PermissionsChecklist — list of permission rows, with a divider between
 * each and a glass success card that fades in when every required item
 * is granted. A toast also fires once when all required permissions
 * flip to granted, so the user gets confirmation even if they're
 * scrolled or focused elsewhere.
 *
 * Style values mirror the Yansu reference; colors come from Alma tokens
 * where possible, with calibrated blue accents (#2f7ae5 / #8ab4f8) for
 * the granted check + Grant button — Alma's --accent renders bright
 * green in dark mode (per CLAUDE.md), which is wrong for actionable UI.
 */

import { useEffect, useRef } from 'react';
import { CheckCircle2 } from 'lucide-react';
import { toast } from 'sonner';
import type { PermissionItem, PlatformPermissions } from '@/hooks/usePermissions';
import { PermissionCard } from './PermissionCard';

interface Props {
    permissions: PlatformPermissions | null;
    loading: boolean;
    allGranted: boolean;
    onRequestPermission: (item: PermissionItem) => void;
}

export function PermissionsChecklist({ permissions, loading, allGranted, onRequestPermission }: Props) {
    const hasItems = (permissions?.items ?? []).length > 0;
    const toastFired = useRef(false);

    useEffect(() => {
        if (toastFired.current || !permissions || !hasItems) return;
        const allRequiredGranted = permissions.items.filter(i => i.required).every(i => i.granted);
        if (allRequiredGranted) {
            toastFired.current = true;
            toast('Permissions configured', {
                description: 'Alma can now read your focused window and capture screen context.',
                duration: 6000,
                icon: <CheckCircle2 className="h-4 w-4 text-[#2f7ae5] dark:text-[#8ab4f8]" />,
            });
        }
    }, [permissions, hasItems]);

    return (
        <div className="flex flex-col gap-[28px]">
            {!permissions && (
                <span className="block py-4 text-[14px] text-[#939393] dark:text-zinc-500">
                    {loading ? 'Checking permissions…' : 'Could not determine permission status.'}
                </span>
            )}

            {permissions && hasItems && (
                <div className="flex flex-col gap-[22px]">
                    {permissions.items.map((item, idx) => (
                        <div key={item.key}>
                            <PermissionCard
                                permKey={item.key}
                                label={item.label}
                                description={item.description}
                                granted={item.granted}
                                actionable={item.actionable}
                                actionLabel={item.actionLabel}
                                onAction={() => onRequestPermission(item)}
                            />
                            {idx < permissions.items.length - 1 && <div className="mt-[22px] h-px w-full bg-[#F5F5F5] dark:bg-white/[0.06]" />}
                        </div>
                    ))}
                </div>
            )}

            {permissions && !hasItems && <SuccessCard text={`No permissions required on ${displayPlatform(permissions.platform)}.`} />}

            {allGranted && permissions && hasItems && <SuccessCard text="All set. You can move on whenever you're ready." withFade />}
        </div>
    );
}

function SuccessCard({ text, withFade = false }: { text: string; withFade?: boolean }) {
    return (
        <div
            className={`flex items-center gap-3 rounded-[14px] border border-white/75 bg-gradient-to-br from-white/55 to-[rgba(219,234,254,0.4)] px-5 py-4 text-[13px] text-[#2a2320] shadow-[inset_0_1px_0_rgba(255,255,255,0.95),inset_0_-1px_0_rgba(59,130,246,0.06),0_1px_2px_rgba(76,102,140,0.04),0_8px_24px_rgba(76,102,140,0.08),0_24px_48px_rgba(76,102,140,0.05)] backdrop-blur-[20px] backdrop-saturate-200 dark:border-white/10 dark:from-white/[0.05] dark:to-[rgba(59,130,246,0.08)] dark:text-white/85 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.05),0_4px_16px_rgba(0,0,0,0.25)] ${
                withFade ? 'animate-in fade-in zoom-in-[0.97] duration-300 motion-reduce:animate-none' : ''
            }`}
        >
            <CheckCircle2 className="h-4 w-4 shrink-0 text-[#2f7ae5] dark:text-[#8ab4f8]" />
            {text}
        </div>
    );
}

function displayPlatform(p: string): string {
    if (p === 'darwin') return 'macOS';
    if (p === 'win32') return 'Windows';
    if (p === 'linux') return 'Linux';
    return p;
}
