/**
 * PermissionCard — one row in the PermissionsChecklist.
 *
 * Visually mirrors Yansu's permission-row: a 29×29 rounded icon square
 * (gradient + glass when granted, flat muted when pending), a label +
 * description block, and a right-aligned Grant button or pending hint.
 *
 * Sizing/spacing values are deliberately copied from Yansu so the two
 * apps feel related — only the colors come from Alma's tokens.
 */

import type { ReactNode } from 'react';
import { Accessibility, MonitorUp, Shield } from 'lucide-react';
import type { PermissionKey } from '@/hooks/usePermissions';

const ICON_CLASS = 'h-[18px] w-[18px] stroke-[1.5]';

const PERMISSION_ICONS: Record<PermissionKey, ReactNode> = {
    accessibility: <Accessibility className={ICON_CLASS} />,
    screen_recording: <MonitorUp className={ICON_CLASS} />,
};

const DEFAULT_ICON: ReactNode = <Shield className={ICON_CLASS} />;

function GrantedCheck() {
    return (
        <svg
            className="h-[18px] w-[18px] text-[#2f7ae5] dark:text-[#8ab4f8]"
            viewBox="0 0 24 24"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden="true"
        >
            <path d="M7.5 12L10.5 15L16.5 9" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
    );
}

interface Props {
    permKey: PermissionKey;
    label: string;
    description: string;
    granted: boolean;
    actionable: boolean;
    actionLabel?: string;
    onAction?: () => void;
    pendingLabel?: string;
}

export function PermissionCard({ permKey, label, description, granted, actionable, actionLabel = 'Grant', onAction, pendingLabel = 'Pending' }: Props) {
    const icon = PERMISSION_ICONS[permKey] ?? DEFAULT_ICON;

    return (
        <div className="flex items-center gap-[26px]">
            <div className="flex flex-1 min-w-0 items-center gap-[12px]">
                <div
                    className={`flex h-[29px] w-[29px] shrink-0 items-center justify-center rounded-[8px] transition-colors duration-300 motion-reduce:duration-0 ${
                        granted
                            ? 'border border-white/75 bg-gradient-to-br from-white/60 to-[rgba(219,234,254,0.45)] backdrop-blur-[14px] backdrop-saturate-200 shadow-[inset_0_1px_0_rgba(255,255,255,0.95),0_1px_2px_rgba(59,130,246,0.06),0_4px_12px_rgba(76,102,140,0.08)] dark:border-white/10 dark:from-white/[0.06] dark:to-[rgba(59,130,246,0.1)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06),0_2px_6px_rgba(0,0,0,0.25)]'
                            : 'bg-[#F5F5F5] text-[#939393] dark:bg-white/[0.04] dark:text-zinc-500'
                    }`}
                >
                    {granted ? <GrantedCheck /> : icon}
                </div>
                <div className="flex min-w-0 flex-1 flex-col gap-[4px]">
                    <span
                        className={`text-[14px] font-semibold leading-[16px] ${
                            granted ? 'text-[#939393] dark:text-zinc-500' : 'text-[#0d0d0d] dark:text-zinc-100'
                        }`}
                    >
                        {label}
                    </span>
                    <span className="text-[12px] leading-[20px] text-[#939393] dark:text-zinc-500">{description}</span>
                </div>
            </div>
            {!granted && actionable && onAction && (
                <button
                    type="button"
                    onClick={event => {
                        event.preventDefault();
                        onAction();
                    }}
                    className="shrink-0 cursor-pointer rounded-[8px] border border-[#09f] bg-transparent px-[8px] py-[3px] text-[14px] leading-[20px] text-[#09f] backdrop-blur-[2px] transition-colors hover:bg-[#09f]/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#09f]/40 dark:border-[#8ab4f8] dark:text-[#8ab4f8] dark:hover:bg-[#8ab4f8]/10"
                >
                    {actionLabel}
                </button>
            )}
            {!granted && !actionable && <span className="shrink-0 text-[12px] text-[#939393] dark:text-zinc-500">{pendingLabel}</span>}
        </div>
    );
}
