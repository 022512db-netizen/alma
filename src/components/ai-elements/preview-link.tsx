'use client';

import { memo, useCallback } from 'react';
import { AppWindow } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { openPreviewLive } from '@/lib/previewLink';

// A refined inline chip for a localhost preview URL that appears in assistant message
// text. One click opens the Artifact Sidebar's Preview tab and boots the workspace
// preview server. It stays quiet: a hairline primary tint, a small window glyph, and
// the host:port in mono — deepening gently on hover rather than lifting or glowing.
export const PreviewLinkChip = memo(function PreviewLinkChip({ url, label, className }: { url: string; label: string; className?: string }) {
    const { t } = useI18n();
    const open = useCallback(() => openPreviewLive(url), [url]);

    return (
        <button
            type="button"
            onClick={open}
            title={t('chat.previewLink.open')}
            data-preview-url={url}
            className={cn(
                'group/preview mx-px inline-flex max-w-full items-center gap-1.5 whitespace-nowrap align-middle',
                'rounded-md border border-primary/25 bg-primary/[0.06] px-2 py-0.5',
                'text-[0.85em] font-medium leading-normal text-primary no-underline',
                'transition-colors duration-150 ease-out',
                'hover:border-primary/45 hover:bg-primary/[0.12]',
                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/35',
                className
            )}
        >
            <AppWindow className="size-3.5 shrink-0 opacity-70 transition-opacity duration-150 group-hover/preview:opacity-100" aria-hidden />
            <span className="truncate font-mono">{label}</span>
        </button>
    );
});
