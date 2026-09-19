import type { ComponentType } from 'react';
import {
    Blocks,
    Bot,
    Brain,
    Clock,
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
    Terminal,
    Wand2,
    Boxes,
    ListChecks,
    LayoutGrid,
    Mail,
    Milestone,
    type LucideProps,
    Gem,
    Layers,
    CalendarDays,
    Paperclip,
} from 'lucide-react';
import type { ReferenceKind } from '@/lib/references/core';

// eslint-disable-next-line react-refresh/only-export-components
export const REFERENCE_KIND_ICONS: Record<ReferenceKind, ComponentType<LucideProps>> = {
    date: CalendarDays,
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
    artifact: Blocks,
    tool: Terminal,
    task: ListChecks,
    provider: Boxes,
    cron: Clock,
    module: LayoutGrid,
    mail: Mail,
    rearview: Milestone,
    crystal: Gem,
    bundle: Layers,
    scratch: Paperclip,
};

export function ReferenceKindIcon({ kind, className, size = 14 }: { kind: ReferenceKind; className?: string; size?: number }) {
    const Icon = REFERENCE_KIND_ICONS[kind] ?? File;
    return <Icon size={size} strokeWidth={1.8} className={className} aria-hidden="true" />;
}
