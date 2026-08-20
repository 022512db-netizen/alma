import type { ComponentType } from 'react';
import {
    Bot,
    Brain,
    Cpu,
    File,
    Flag,
    FolderKanban,
    ListTree,
    MessageCircle,
    MessageSquareText,
    Plug,
    Quote,
    ScrollText,
    Server,
    Wand2,
    type LucideProps,
} from 'lucide-react';
import type { ReferenceKind } from '@/lib/references/core';

export const REFERENCE_KIND_ICONS: Record<ReferenceKind, ComponentType<LucideProps>> = {
    file: File,
    project: FolderKanban,
    host: Server,
    agent: Bot,
    skill: Wand2,
    prompt: ScrollText,
    thread: MessageCircle,
    message: MessageSquareText,
    snippet: Quote,
    mission: Flag,
    plan: ListTree,
    mcp: Plug,
    model: Cpu,
    memory: Brain,
};

export function ReferenceKindIcon({ kind, className, size = 14 }: { kind: ReferenceKind; className?: string; size?: number }) {
    const Icon = REFERENCE_KIND_ICONS[kind] ?? File;
    return <Icon size={size} strokeWidth={1.8} className={className} aria-hidden="true" />;
}
