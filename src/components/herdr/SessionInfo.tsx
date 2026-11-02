// What Claude Code shows under its prompt box, read from the session's
// transcript: the model and its effort, the permission mode when it isn't the
// default, the folder and branch, and how full the context is. Only what the
// transcript says shows; nothing is guessed.

import { Brain, Folder, GitBranch, Layers, ShieldAlert } from 'lucide-react';
import type { ReactNode } from 'react';
import { useI18n } from '@/hooks/useI18n';
import { abbreviateHome, compactTokens, modelDisplayName, truncateMiddle, type HerdrAgentSettings } from '@/lib/herdr/models';

/** Folders longer than this are cut in the middle; the tooltip has the whole path. */
const CWD_MAX = 48;

const EFFORTS = new Set(['low', 'medium', 'high', 'xhigh', 'max', 'auto']);
const MODES = new Set(['plan', 'acceptEdits', 'bypassPermissions', 'auto', 'dontAsk']);

function Item({ icon, title, children, className }: { icon?: ReactNode; title: string; children: ReactNode; className?: string }) {
    return (
        <span title={title} className={`flex max-w-full min-w-0 items-center gap-1 ${className ?? ''}`}>
            {icon}
            <span className="truncate text-left">{children}</span>
        </span>
    );
}

export function SessionInfo({ settings, home }: { settings: HerdrAgentSettings | null; home: string | null }) {
    const { t } = useI18n();
    if (!settings) return null;
    const { model, effort, cwd, gitBranch, permissionMode, contextTokens } = settings;
    const parts: ReactNode[] = [];
    if (model) {
        const name = modelDisplayName(model);
        const level = effort ? (EFFORTS.has(effort) ? t(`herdr.info.effort.${effort}`) : effort) : null;
        parts.push(
            <Item
                key="model"
                icon={<Brain className="size-3 shrink-0" />}
                title={[t('herdr.info.model', { model }), level].filter(Boolean).join('\n')}
                className="shrink-0"
            >
                {name}
                {level && <span className="text-muted-foreground/70"> · {level}</span>}
            </Item>
        );
    }
    if (permissionMode && permissionMode !== 'default') {
        const label = MODES.has(permissionMode) ? t(`herdr.info.mode.${permissionMode}`) : permissionMode;
        parts.push(
            <Item key="mode" icon={<ShieldAlert className="size-3 shrink-0" />} title={t('herdr.info.modeTitle', { mode: label })} className="shrink-0">
                {label}
            </Item>
        );
    }
    if (cwd) {
        const shown = abbreviateHome(cwd, home);
        parts.push(
            <Item key="cwd" icon={<Folder className="size-3 shrink-0" />} title={cwd} className="min-w-[4rem] shrink">
                {truncateMiddle(shown, CWD_MAX)}
            </Item>
        );
    }
    if (cwd && gitBranch) {
        parts.push(
            <Item
                key="branch"
                icon={<GitBranch className="size-3 shrink-0" />}
                title={t('herdr.info.branch', { branch: gitBranch })}
                className="min-w-[3rem] shrink"
            >
                {gitBranch}
            </Item>
        );
    }
    if (contextTokens) {
        parts.push(
            <Item
                key="context"
                icon={<Layers className="size-3 shrink-0" />}
                title={t('herdr.info.contextTitle', { tokens: contextTokens.toLocaleString() })}
                className="shrink-0"
            >
                {t('herdr.info.context', { tokens: compactTokens(contextTokens) })}
            </Item>
        );
    }
    if (!parts.length) return null;
    return (
        <div
            data-herdr-session-info=""
            className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 px-1 pt-1.5 text-xs leading-4 text-muted-foreground select-none"
        >
            {parts}
        </div>
    );
}
