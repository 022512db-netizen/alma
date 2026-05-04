/**
 * PermissionsScreen — the onboarding-style "step" that shows the permission
 * checklist with a heading, intro, local-processing reassurance line, and a
 * Back/Continue footer. Modeled after Yansu's PermissionsStep so the visual
 * vocabulary matches across sibling apps in /Users/me/workspace/projects.
 *
 * Self-contained: it pulls live permissions from the usePermissions hook,
 * exposes only onBack / onContinue callbacks. The host (first-launch flow,
 * Settings tab, anywhere else) decides what those buttons mean. By default
 * Continue is enabled even when not everything is granted — the screen is
 * always reachable from Settings, and forcing the user to grant everything
 * before they can use the app is a hostile pattern.
 */

import { usePermissions } from '@/hooks/usePermissions';
import { PermissionsChecklist } from './PermissionsChecklist';

interface Props {
    /** Continue button handler. The screen never blocks on permission state. */
    onContinue: () => void;
    /** Optional Back button — hidden when not provided. */
    onBack?: () => void;
    /** Override copy. Defaults to "Permissions". */
    title?: string;
    /** Override the intro paragraph. */
    intro?: string;
    continueLabel?: string;
    backLabel?: string;
}

export function PermissionsScreen({
    onContinue,
    onBack,
    title = 'Permissions',
    intro = 'Alma needs a couple of system permissions to do its best work. You can grant them now, skip and grant later from Settings — your call.',
    continueLabel = 'Continue',
    backLabel = 'Back',
}: Props) {
    const { permissions, loading, requestPermission, allGranted } = usePermissions();

    return (
        <div className="flex min-h-0 flex-1 flex-col">
            {/* Scrollable content */}
            <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
                <div className="mx-auto flex w-full max-w-lg flex-col gap-[32px] pt-[40px] pb-[16px]">
                    <div className="flex flex-col gap-[16px]">
                        <h3 className="text-[24px] font-normal leading-[36px] tracking-[0.3955px] text-[#0d0d0d] dark:text-zinc-100">{title}</h3>
                        <p className="text-[14px] leading-[22px] text-[#939393] dark:text-zinc-400">{intro}</p>
                        <p className="mt-[4px] text-[13px] leading-[22px] text-[#6b5e52] dark:text-zinc-400">
                            Everything stays <strong className="font-semibold text-[#2f7ae5] dark:text-[#8ab4f8]">on your machine</strong> — Alma only reads
                            what it needs to answer your current question.
                        </p>
                    </div>

                    <PermissionsChecklist permissions={permissions} loading={loading} allGranted={allGranted} onRequestPermission={requestPermission} />
                </div>
            </div>

            {/* Fixed footer */}
            <div className="flex shrink-0 items-center justify-between bg-background pt-4 pb-2">
                {onBack ? (
                    <button
                        type="button"
                        onClick={onBack}
                        className="rounded-sm text-[14px] tracking-[-0.1504px] text-[#939393] transition-colors hover:text-[#0d0d0d] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[#8ab4f8]/50 dark:text-zinc-500 dark:hover:text-zinc-200"
                    >
                        {backLabel}
                    </button>
                ) : (
                    <span />
                )}
                <button
                    type="button"
                    onClick={onContinue}
                    className="relative h-10 cursor-pointer rounded-[12px] bg-[#0d0d0d] px-6 text-[14px] font-medium leading-5 tracking-[-0.1504px] text-white shadow-[0_1px_0_rgba(255,255,255,0.06)_inset,0_1px_2px_rgba(0,0,0,0.18)] transition-opacity hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#8ab4f8]/40 focus-visible:ring-offset-2 focus-visible:ring-offset-background dark:bg-white dark:text-[#0d0d0d]"
                >
                    {continueLabel}
                </button>
            </div>
        </div>
    );
}
