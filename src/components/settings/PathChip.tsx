import { cn } from '@/lib/utils';

/**
 * A file path on one line. When it does not fit, the start is elided
 * ("…/plugins/openai-codex-auth"): the end is what tells two paths apart.
 * The full path shows on hover.
 */
export function PathChip({ path, className }: { path: string; className?: string }) {
    return (
        <code dir="rtl" title={path} className={cn('truncate text-left text-xs bg-muted px-1.5 py-0.5 rounded', className)}>
            <bdi dir="ltr">{path}</bdi>
        </code>
    );
}
