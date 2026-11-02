// One pane's conversation, item by item: what the user sent, the agent's
// replies and thinking, and its tool calls. A port of the iOS client's
// AgentChatItems and AgentSubagentSheet.

import { memo, useContext, useEffect, useState } from 'react';
import { AnimatePresence, motion } from 'framer-motion';
import {
    AlertCircle,
    Check,
    ChevronRight,
    Circle,
    CircleCheck,
    CircleDot,
    Clock,
    Dot,
    FilePen,
    FileText,
    History,
    Globe,
    Hourglass,
    ListChecks,
    Loader2,
    MessageSquare,
    PenLine,
    Pencil,
    Puzzle,
    Search,
    Square,
    SquareTerminal,
    Users,
    Wrench,
    X,
    type LucideIcon,
} from 'lucide-react';
import { Response } from '@/components/ai-elements/response';
import { CodeBlock } from '@/components/ai-elements/code-block';
import { WebLink } from '@/components/ai-elements/web-link';
import { ITEM, RISE, Reveal } from './motion';
import { EditToolDiff } from '@/components/ai-elements/edit-tool-diff';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { splitLinks } from '@/lib/linkLabel';
import { AnnotateContext } from '@/lib/herdr/annotate';
import type { HerdrBackend } from '@/lib/herdr/backend';
import {
    firstString,
    imagePathsIn,
    mediaPath,
    noticeEvent,
    parseChatPage,
    type HerdrChatItem,
    type HerdrQueuedMessage,
    type HerdrToolCall,
    type NoticeEvent,
    type NoticeEventState,
} from '@/lib/herdr/models';

/* eslint-disable @typescript-eslint/no-explicit-any */

/** Text sent with `<pasted_content>` around it, shown without the tags. */
// eslint-disable-next-line react-refresh/only-export-components
export const displayQueued = (text: string) => text.replace(/<\/?pasted_content[^>]*>/g, '').trim();

const str = (v: any): string | null => (typeof v === 'string' ? v : null);

/**
 * Opens an image in the lightbox with every image of its chat beside it, in
 * the chat's order, so ← → (or the arrows) page through them.
 */
function openInLightbox(img: HTMLImageElement, url: string, chat: string | undefined) {
    const shown = img.closest('[data-herdr-chat]')?.querySelectorAll<HTMLImageElement>('img[data-herdr-image]') ?? [];
    const urls = [...new Set([...shown].map(i => i.getAttribute('src')).filter((u): u is string => !!u))];
    if (!urls.includes(url)) urls.splice(0, urls.length, url);
    void window.lightboxWindow?.open?.({
        images: urls.map(u => ({ id: u, mediaType: 'image/png', url: u, herdrChat: chat })),
        currentIndex: urls.indexOf(url),
    });
}

function RemoteImage({ backend, src, maxHeight = 260 }: { backend: HerdrBackend; src: string; maxHeight?: number }) {
    const { t } = useI18n();
    const annotate = useContext(AnnotateContext);
    const url = backend.url(mediaPath(src));
    const [failed, setFailed] = useState(false);
    if (failed) return null;
    return (
        <div className="group relative max-w-full">
            <img
                src={url}
                alt=""
                loading="lazy"
                onError={() => setFailed(true)}
                data-herdr-image=""
                onClick={e => openInLightbox(e.currentTarget, url, annotate?.chat)}
                className="max-w-full cursor-zoom-in rounded-lg border border-border/60 bg-muted/40 object-contain"
                style={{ maxHeight }}
            />
            {annotate && (
                <button
                    type="button"
                    onClick={() => annotate.open(url)}
                    className="absolute top-2 right-2 flex items-center gap-1 rounded-full bg-black/60 px-2.5 py-1 text-[11.5px] text-white opacity-0 backdrop-blur-sm transition-opacity group-hover:opacity-100 hover:bg-black/75 focus-visible:opacity-100"
                >
                    <PenLine className="size-3" />
                    {t('herdr.annotate.action')}
                </button>
            )}
        </div>
    );
}

/** Typed text with its links made clickable, each behind its site's favicon. */
function LinkedText({ text }: { text: string }) {
    return (
        <>
            {splitLinks(text).map((part, i) =>
                'url' in part ? (
                    <WebLink key={i} href={part.url} title={part.url}>
                        {part.url}
                    </WebLink>
                ) : (
                    part.text
                )
            )}
        </>
    );
}

function UserBubble({ backend, item }: { backend: HerdrBackend; item: HerdrChatItem }) {
    const { t } = useI18n();
    const text = item.text ?? '';
    const images = [...item.images.map(i => i.url), ...imagePathsIn(text)];
    return (
        <div className="flex flex-col items-end gap-1.5 pl-12">
            {images.map(src => (
                <RemoteImage key={src} backend={backend} src={src} maxHeight={220} />
            ))}
            {text && (
                <div className="max-w-full select-text whitespace-pre-wrap break-words rounded-2xl bg-muted px-3.5 py-2.5 text-[14px] leading-[1.55] text-foreground">
                    <LinkedText text={displayQueued(text)} />
                </div>
            )}
            {item.queued && (
                <span className="flex items-center gap-1 text-[11px] text-muted-foreground/80">
                    <Clock className="size-3" />
                    {t('herdr.chat.sentWhileWorking')}
                </span>
            )}
        </div>
    );
}

function AssistantText({ backend, text }: { backend: HerdrBackend; text: string }) {
    return (
        <div className="flex min-w-0 flex-col gap-2 text-[14.5px] leading-[1.72]">
            <Response>{text}</Response>
            {imagePathsIn(text).map(src => (
                <RemoteImage key={src} backend={backend} src={src} />
            ))}
        </div>
    );
}

function ThinkingView({ text }: { text: string }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    return (
        <div className="flex flex-col">
            <button
                type="button"
                onClick={() => setOpen(o => !o)}
                className="flex w-fit items-center gap-1 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground"
            >
                {t('herdr.chat.thinking')}
                <ChevronRight className={cn('size-3 transition-transform duration-200 ease-out', open && 'rotate-90')} strokeWidth={2.5} />
            </button>
            <Reveal open={open} className="pt-1.5">
                <div className="select-text whitespace-pre-wrap border-l-2 border-border pl-2.5 text-[12.5px] italic leading-relaxed text-muted-foreground">
                    {text}
                </div>
            </Reveal>
        </div>
    );
}

/**
 * Something the chat notes in passing. Word of work the agent set going
 * (`Agent "w36" finished`) is an event line with its state, opening to what
 * the job printed; a short note such as "Interrupted" divides the chat; a
 * long one is set off at the side, folded past four lines.
 */
function NoticeView({ text, tool }: { text: string; tool: HerdrToolCall | null }) {
    const [open, setOpen] = useState(false);
    const body = text.trim();
    const event = noticeEvent(body);
    if (event) return <NoticeEventView event={event} tool={tool} />;
    if (body.length <= 80 && !body.includes('\n')) {
        return (
            <div className="flex items-center gap-3 py-0.5 text-[11.5px] text-muted-foreground/80">
                <span className="h-px flex-1 bg-gradient-to-r from-transparent to-border" />
                <span className="max-w-[70%] select-text truncate">{body}</span>
                <span className="h-px flex-1 bg-gradient-to-l from-transparent to-border" />
            </div>
        );
    }
    // The clamp sits on the inner span: on a padded box it clips at the
    // padding edge, so half of the fifth line shows under the ellipsis.
    return (
        <button
            type="button"
            onClick={() => setOpen(o => !o)}
            aria-expanded={open}
            className="w-full cursor-default border-l-2 border-border/80 pl-3 text-left text-[12.5px] leading-relaxed text-muted-foreground"
        >
            <span className={cn('select-text whitespace-pre-wrap break-words', !open && 'line-clamp-4')}>{body}</span>
        </button>
    );
}

const EVENT_MARK: Record<NoticeEventState, { Icon: LucideIcon; tone: string }> = {
    done: { Icon: Check, tone: 'bg-emerald-500/12 text-emerald-600 dark:text-emerald-400' },
    failed: { Icon: X, tone: 'bg-destructive/12 text-destructive' },
    waiting: { Icon: Hourglass, tone: 'bg-amber-500/12 text-amber-600 dark:text-amber-400' },
    stopped: { Icon: Square, tone: 'bg-muted text-muted-foreground' },
    other: { Icon: Dot, tone: 'bg-muted text-muted-foreground' },
};

function NoticeEventView({ event, tool }: { event: NoticeEvent; tool: HerdrToolCall | null }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const { Icon, tone } = EVENT_MARK[event.state];
    const opens = !!tool && (!!tool.result || Object.keys(tool.input).length > 0);
    let state: string;
    if (event.state === 'failed' && event.exitCode !== null) state = t('herdr.chat.event.exit', { code: event.exitCode });
    else if (event.state === 'done') state = t(event.subject === 'command' ? 'herdr.chat.event.completed' : 'herdr.chat.event.finished');
    else if (event.state === 'other') state = event.rest;
    else state = t(`herdr.chat.event.${event.state}`);
    return (
        <div className="flex min-w-0 flex-col">
            <button
                type="button"
                onClick={() => opens && setOpen(o => !o)}
                aria-expanded={opens ? open : undefined}
                className={cn('group flex w-fit max-w-full min-w-0 items-center gap-2 py-0.5 text-left text-[12.5px]', !opens && 'cursor-default')}
            >
                <span className={cn('grid size-4 shrink-0 place-items-center rounded-full', tone)}>
                    <Icon
                        className={event.state === 'other' ? 'size-4' : 'size-2.5'}
                        strokeWidth={event.state === 'stopped' ? 0 : 3}
                        fill={event.state === 'stopped' ? 'currentColor' : 'none'}
                    />
                </span>
                <span className="shrink-0 text-muted-foreground">{t(`herdr.chat.event.${event.subject}`)}</span>
                <span className="min-w-0 select-text truncate font-medium text-foreground/85">{event.name}</span>
                <span className={cn('shrink-0', event.state === 'failed' ? 'text-destructive/90' : 'text-muted-foreground/80')}>{state}</span>
                {opens && (
                    <ChevronRight
                        className={cn(
                            'size-3 shrink-0 text-muted-foreground/50 transition-[transform,color] duration-200 ease-out group-hover:text-muted-foreground',
                            open && 'rotate-90'
                        )}
                        strokeWidth={2.5}
                    />
                )}
            </button>
            {tool && (
                <Reveal open={open} className="pt-1.5 pl-6">
                    <div className="rounded-[10px] border border-border/70 bg-muted/35 p-3">
                        <ToolDetail tool={tool} />
                    </div>
                </Reveal>
            )}
        </div>
    );
}

/**
 * A slash command the agent ran itself (`/skills`), as the user sent it. One
 * that Claude Code only showed on the terminal says so, with the way there.
 */
function CommandBubble({ text, onTerminal, onShowScreen }: { text: string; onTerminal?: boolean; onShowScreen?: () => void }) {
    const { t } = useI18n();
    return (
        <div className="flex flex-col items-end gap-1 pl-12">
            <div className="max-w-full select-text whitespace-pre-wrap break-words rounded-2xl bg-muted px-3.5 py-2 font-mono text-[13px] leading-[1.55] text-foreground">
                {text.trim()}
            </div>
            {onTerminal && (
                <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground/80">
                    {t('herdr.chat.commandOnTerminal')}
                    {onShowScreen && (
                        <button
                            type="button"
                            onClick={onShowScreen}
                            className="flex items-center gap-1 font-medium text-muted-foreground hover:text-foreground"
                        >
                            <SquareTerminal className="size-3" />
                            {t('herdr.pane.showScreen')}
                        </button>
                    )}
                </span>
            )}
        </div>
    );
}

/** What a slash command printed (`/context`, `/skills`): as it came out, folded when long. */
function CommandOutput({ text }: { text: string }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const long = text.split('\n').length > 12 || text.length > 900;
    return (
        <div className="flex min-w-0 flex-col items-start gap-1">
            <pre
                className={cn(
                    'max-w-full select-text overflow-x-auto whitespace-pre rounded-lg border border-border/60 bg-muted/40 px-3 py-2 text-left font-mono text-[11.5px] leading-[1.5] text-muted-foreground',
                    long && !open && 'max-h-[220px] overflow-y-hidden'
                )}
            >
                {text}
            </pre>
            {long && (
                <button type="button" onClick={() => setOpen(o => !o)} className="text-[11px] text-muted-foreground hover:text-foreground" aria-expanded={open}>
                    {open ? t('herdr.chat.outputLess') : t('herdr.chat.outputMore')}
                </button>
            )}
        </div>
    );
}

/** Claude Code's recap of an idle session: where things stand and what's next. */
function RecapView({ text }: { text: string }) {
    const { t } = useI18n();
    return (
        <div className="rounded-xl border border-border/60 bg-muted/40 px-3.5 py-2.5">
            <div className="mb-1 flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground">
                <History className="size-3.5" />
                {t('herdr.chat.recap')}
            </div>
            <div className="select-text text-left text-[13px] leading-relaxed text-foreground/90">
                <Response>{text.trim()}</Response>
            </div>
        </div>
    );
}

/** A message an agent-teams teammate sent to this session: one line until opened, as Claude Code's own view shows it. */
function TeammateView({ item }: { item: HerdrChatItem }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const text = item.text?.trim() ?? '';
    const preview = item.summary?.trim() || text.split('\n', 1)[0];
    return (
        <div className="overflow-hidden rounded-[10px] border border-border/70 bg-muted/35">
            <button
                type="button"
                onClick={() => setOpen(o => !o)}
                aria-expanded={open}
                className="flex w-full min-w-0 items-center gap-2 px-3 py-2 text-left transition-colors hover:bg-muted/50"
            >
                <MessageSquare className="size-3.5 shrink-0 text-muted-foreground" strokeWidth={2} />
                <span className="shrink-0 text-[12.5px] font-semibold text-foreground">{t('herdr.chat.teammateMessage', { name: item.from ?? '?' })}</span>
                <span className="min-w-0 flex-1 truncate text-left text-[12.5px] text-muted-foreground">{open ? '' : preview}</span>
                <ChevronRight
                    className={cn('size-3 shrink-0 text-muted-foreground transition-transform duration-200 ease-out', open && 'rotate-90')}
                    strokeWidth={2.5}
                />
            </button>
            <Reveal open={open}>
                <div className="select-text border-t border-border/70 px-3 py-2.5 text-left text-[13px] leading-relaxed text-foreground/90">
                    <Response>{text}</Response>
                </div>
            </Reveal>
        </div>
    );
}

const TOOL_ICONS: Record<string, LucideIcon> = {
    Bash: SquareTerminal,
    BashOutput: SquareTerminal,
    Read: FileText,
    Write: FilePen,
    Edit: Pencil,
    MultiEdit: Pencil,
    NotebookEdit: Pencil,
    Grep: Search,
    Glob: Search,
    WebFetch: Globe,
    WebSearch: Globe,
    Task: Users,
    Agent: Users,
    TodoWrite: ListChecks,
};

const toolIcon = (name: string) => TOOL_ICONS[name] ?? (name.startsWith('mcp__') ? Puzzle : Wrench);

const isSubagent = (tool: HerdrToolCall) => tool.name === 'Agent' || tool.name === 'Task';

function ToolStatus({ tool }: { tool: HerdrToolCall }) {
    if (!tool.done) return <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />;
    if (tool.isError) return <AlertCircle className="size-3.5 shrink-0 text-destructive" />;
    return <Check className="size-3.5 shrink-0 text-muted-foreground/70" strokeWidth={2.5} />;
}

function TodoList({ todos }: { todos: any[] }) {
    return (
        <div className="flex flex-col gap-1.5">
            {todos.map((todo, i) => {
                const status = str(todo?.status) ?? '';
                const Icon = status === 'completed' ? CircleCheck : status === 'in_progress' ? CircleDot : Circle;
                return (
                    <div key={i} className="flex items-start gap-2 text-[12.5px]">
                        <Icon className={cn('mt-0.5 size-3.5 shrink-0', status === 'in_progress' ? 'text-foreground' : 'text-muted-foreground')} />
                        <span className={cn('text-left', status === 'completed' ? 'text-muted-foreground line-through' : 'text-foreground')}>
                            {str(todo?.content)}
                        </span>
                    </div>
                );
            })}
        </div>
    );
}

function ToolDetail({ tool }: { tool: HerdrToolCall }) {
    const input = tool.input as Record<string, any>;
    const filePath = str(input.file_path);
    let body: React.ReactNode = null;
    switch (tool.name) {
        case 'Bash':
            if (str(input.command)) body = <CodeBlock code={input.command} language="bash" />;
            break;
        case 'Edit':
            body = <EditToolDiff oldString={str(input.old_string) ?? ''} newString={str(input.new_string) ?? ''} filePath={filePath ?? undefined} />;
            break;
        case 'MultiEdit':
            body = (Array.isArray(input.edits) ? input.edits : []).map((e: any, i: number) => (
                <EditToolDiff key={i} oldString={str(e?.old_string) ?? ''} newString={str(e?.new_string) ?? ''} filePath={filePath ?? undefined} />
            ));
            break;
        case 'Write':
            if (str(input.content) !== null) body = <CodeBlock code={input.content} language={filePath?.split('.').pop() ?? 'text'} />;
            break;
        case 'TodoWrite':
            body = <TodoList todos={Array.isArray(input.todos) ? input.todos : []} />;
            break;
        default:
            if (Object.keys(input).length) body = <CodeBlock code={JSON.stringify(input, null, 2)} language="json" />;
    }
    return (
        <div className="flex min-w-0 flex-col gap-2.5 text-[12.5px]">
            {body}
            {filePath && tool.name !== 'Edit' && tool.name !== 'MultiEdit' && (
                <div className="select-text font-mono text-[11.5px] text-muted-foreground">{filePath}</div>
            )}
            {tool.result && tool.name !== 'TodoWrite' && (
                <pre
                    className={cn(
                        'max-h-[260px] select-text overflow-auto whitespace-pre-wrap break-words font-mono text-[12px] leading-relaxed',
                        tool.isError ? 'text-destructive' : 'text-muted-foreground'
                    )}
                >
                    {tool.result}
                </pre>
            )}
        </div>
    );
}

function ToolCard({ backend, paneID, tool }: { backend: HerdrBackend; paneID: string; tool: HerdrToolCall }) {
    const [open, setOpen] = useState(false);
    const [subagent, setSubagent] = useState(false);
    const Icon = toolIcon(tool.name);
    return (
        <div className={cn('overflow-hidden rounded-[10px] border bg-muted/35', tool.isError ? 'border-destructive/35' : 'border-border/70')}>
            <button
                type="button"
                onClick={() => (isSubagent(tool) ? setSubagent(true) : setOpen(o => !o))}
                className="flex w-full min-w-0 items-center gap-2 px-3 py-2 text-left transition-colors hover:bg-muted/50"
            >
                <Icon className="size-3.5 shrink-0 text-muted-foreground" strokeWidth={2} />
                <span className="shrink-0 text-[12.5px] font-semibold text-foreground">{tool.name}</span>
                <span className="min-w-0 flex-1 truncate text-left text-[12.5px] text-muted-foreground">{tool.summary}</span>
                <ToolStatus tool={tool} />
            </button>
            {open && (
                <div className="border-t border-border/70 p-3">
                    <ToolDetail tool={tool} />
                </div>
            )}
            {tool.resultImages.length > 0 && (
                <div className="flex gap-2 overflow-x-auto px-3 pb-3">
                    {tool.resultImages.map(img => (
                        <RemoteImage key={img.url} backend={backend} src={img.url} maxHeight={200} />
                    ))}
                </div>
            )}
            {subagent && <SubagentDialog backend={backend} paneID={paneID} tool={tool} onClose={() => setSubagent(false)} />}
        </div>
    );
}

export const ChatItemView = memo(function ChatItemView({
    backend,
    paneID,
    item,
    onShowScreen,
}: {
    backend: HerdrBackend;
    paneID: string;
    item: HerdrChatItem;
    /** Opens the pane's terminal, for a command the agent only showed there. */
    onShowScreen?: () => void;
}) {
    switch (item.kind) {
        case 'user':
            return <UserBubble backend={backend} item={item} />;
        case 'assistant':
            return <AssistantText backend={backend} text={item.text ?? ''} />;
        case 'thinking':
            return <ThinkingView text={item.text ?? ''} />;
        case 'tool':
            return item.tool ? <ToolCard backend={backend} paneID={paneID} tool={item.tool} /> : null;
        case 'notice':
            if (item.command === 'input') return <CommandBubble text={item.text ?? ''} onTerminal={item.onTerminal} onShowScreen={onShowScreen} />;
            if (item.command === 'output') return <CommandOutput text={item.text ?? ''} />;
            return <NoticeView text={item.text ?? ''} tool={item.tool} />;
        case 'recap':
            return <RecapView text={item.text ?? ''} />;
        case 'teammate':
            return <TeammateView item={item} />;
    }
});

type StepKind = 'command' | 'edit' | 'read' | 'search' | 'web' | 'agent' | 'other';

function stepKind(name: string): StepKind {
    const n = name.toLowerCase();
    if (/^(bash|bashoutput|shell|exec_command|local_shell)$/.test(n)) return 'command';
    if (/^(edit|multiedit|write|notebookedit|apply_patch)$/.test(n)) return 'edit';
    if (/^(read|view|read_file)$/.test(n)) return 'read';
    if (/^(grep|glob|ls|find|search)$/.test(n)) return 'search';
    if (/^(webfetch|websearch|web_search)$/.test(n)) return 'web';
    if (n === 'task' || n === 'agent') return 'agent';
    return 'other';
}

const STEP_ORDER: StepKind[] = ['command', 'edit', 'read', 'search', 'web', 'agent', 'other'];

/** "Ran 4 commands, edited 2 files": what a run of tool calls did, in a line. */
function useStepsSummary(tools: HerdrToolCall[]): string {
    const { t } = useI18n();
    const counts = new Map<StepKind, number>();
    const files = new Set<string>();
    for (const tool of tools) {
        const kind = stepKind(tool.name);
        if (kind === 'edit') {
            const path = firstString('file_path', tool.input) ?? firstString('path', tool.input);
            if (path) {
                if (files.has(path)) continue;
                files.add(path);
            }
        }
        counts.set(kind, (counts.get(kind) ?? 0) + 1);
    }
    const parts = STEP_ORDER.filter(k => counts.has(k)).map(k => t(`herdr.steps.${k}`, { count: counts.get(k) }));
    const line = parts.join(t('herdr.steps.separator'));
    return line.charAt(0).toUpperCase() + line.slice(1);
}

/**
 * A run of tool calls and thinking between two messages, folded to one quiet
 * line; open, it shows each call as before.
 */
export function StepsGroup({ backend, paneID, items }: { backend: HerdrBackend; paneID: string; items: HerdrChatItem[] }) {
    const [open, setOpen] = useState(false);
    const tools = items.flatMap(i => (i.kind === 'tool' && i.tool ? [i.tool] : []));
    const summary = useStepsSummary(tools);
    const running = tools.find(tool => !tool.done);
    const images = tools.flatMap(tool => tool.resultImages);
    if (!tools.length) {
        return (
            <div className="flex flex-col gap-3.5">
                {items.map(item => (
                    <ChatItemView key={item.id} backend={backend} paneID={paneID} item={item} />
                ))}
            </div>
        );
    }
    return (
        <div className="flex flex-col">
            <button
                type="button"
                aria-expanded={open}
                onClick={() => setOpen(o => !o)}
                className="flex w-fit max-w-full min-w-0 items-center gap-1 text-left text-[13px] text-muted-foreground transition-colors hover:text-foreground"
            >
                {running && <Loader2 className="mr-0.5 size-3 shrink-0 animate-spin" />}
                <span className="min-w-0 truncate text-left">{running ? (running.summary ?? running.name) : summary}</span>
                {tools.some(tool => tool.isError) && !running && <AlertCircle className="ml-0.5 size-3 shrink-0" />}
                <ChevronRight className={cn('size-3 shrink-0 transition-transform duration-200 ease-out', open && 'rotate-90')} />
            </button>
            <Reveal open={open} className="flex flex-col gap-2 pt-2 pb-1">
                {items.map(item => (
                    <ChatItemView key={item.id} backend={backend} paneID={paneID} item={item} />
                ))}
            </Reveal>
            <Reveal open={!open && images.length > 0} className="flex gap-2 overflow-x-auto pt-2">
                {images.map(img => (
                    <RemoteImage key={img.url} backend={backend} src={img.url} maxHeight={200} />
                ))}
            </Reveal>
        </div>
    );
}

/** Messages sent while the agent works, until it takes them in. */
export function QueuedStack({ queued }: { queued: HerdrQueuedMessage[] }) {
    const { t } = useI18n();
    return (
        <AnimatePresence initial={false}>
            {queued.length > 0 && (
                <motion.div key="queued" {...RISE} className="relative flex flex-col items-end gap-1.5 pl-12">
                    <span className="flex items-center gap-1 text-[11.5px] font-medium text-muted-foreground">
                        <Clock className="size-3" />
                        {t('herdr.chat.queued', { count: queued.length })}
                    </span>
                    <AnimatePresence initial={false} mode="popLayout">
                        {queued.map(q => (
                            <motion.div
                                key={q.id}
                                layout="position"
                                {...ITEM}
                                style={{ originX: 1 }}
                                className="line-clamp-3 max-w-full rounded-2xl border border-border/70 bg-background/80 px-3 py-2 text-[13px] text-muted-foreground"
                            >
                                {displayQueued(q.text)}
                            </motion.div>
                        ))}
                    </AnimatePresence>
                </motion.div>
            )}
        </AnimatePresence>
    );
}

// MARK: - Subagent

type SubagentPhase = 'loading' | 'ready' | 'missing' | 'outdated' | { failed: string };

/** A Claude Code subagent's own transcript, followed every two seconds until it finishes. */
export function SubagentDialog({ backend, paneID, tool, onClose }: { backend: HerdrBackend; paneID: string; tool: HerdrToolCall; onClose: () => void }) {
    const { t } = useI18n();
    const [items, setItems] = useState<HerdrChatItem[]>([]);
    const [phase, setPhase] = useState<SubagentPhase>('loading');
    const [agentType, setAgentType] = useState<string | null>(null);
    const [finished, setFinished] = useState(false);

    useEffect(() => {
        const abort = new AbortController();
        let got = false;
        void (async () => {
            while (!abort.signal.aborted) {
                let done = false;
                try {
                    const q = new URLSearchParams({ pane: paneID, tool: tool.id, limit: '400' });
                    const r = await backend.get(`/api/herdr/subagent?${q}`, abort.signal);
                    const code = r.json?.error?.code;
                    const page = code ? null : parseChatPage(r.json?.page);
                    if (code) {
                        if (!got) setPhase(code === 'subagent_not_found' ? 'missing' : { failed: code });
                        done = code === 'subagent_not_found';
                    } else if (!page) {
                        if (!got) setPhase(r.status === 404 ? 'outdated' : { failed: t('herdr.errors.http', { status: r.status }) });
                        done = r.status === 404;
                    } else {
                        got = true;
                        setItems(page.items);
                        setAgentType(str(r.json?.agent?.type));
                        done = !!r.json?.agent?.finished;
                        setFinished(done);
                        setPhase('ready');
                    }
                } catch (e) {
                    if (abort.signal.aborted) return;
                    if (!got) setPhase({ failed: e instanceof Error ? e.message : String(e) });
                }
                if (done) return;
                await new Promise(r => setTimeout(r, 2000));
            }
        })();
        return () => abort.abort();
    }, [backend, paneID, tool.id, t]);

    const running = !tool.done && !finished;
    const calls = items.filter(i => i.kind === 'tool').length;
    const description = str((tool.input as any).description);

    return (
        <Dialog open onOpenChange={o => !o && onClose()}>
            <DialogContent className="flex max-h-[80vh] max-w-[720px] flex-col">
                <DialogHeader>
                    <DialogTitle>{agentType ?? str((tool.input as any).subagent_type) ?? t('herdr.subagent.title')}</DialogTitle>
                </DialogHeader>
                <div className="min-h-0 flex-1 overflow-y-auto px-6 pb-6">
                    <div className="mb-4 flex flex-col gap-1">
                        {description && <div className="text-[15px] font-semibold">{description}</div>}
                        <div className="text-[12.5px] text-muted-foreground">
                            {running ? t('herdr.subagent.working') : tool.isError ? t('herdr.subagent.failed') : t('herdr.subagent.done')}
                            {calls > 0 && ` · ${t('herdr.subagent.calls', { count: calls })}`}
                        </div>
                    </div>
                    {phase === 'loading' && (
                        <div className="flex justify-center py-10">
                            <Loader2 className="size-5 animate-spin text-muted-foreground" />
                        </div>
                    )}
                    {(phase === 'missing' || phase === 'outdated') && (
                        <div className="flex flex-col gap-3">
                            <p className="text-[12.5px] text-muted-foreground">
                                {t(phase === 'outdated' ? 'herdr.subagent.outdated' : 'herdr.subagent.missing')}
                            </p>
                            {tool.result && <Response>{tool.result}</Response>}
                        </div>
                    )}
                    {typeof phase === 'object' && (
                        <div className="flex flex-col items-center gap-1 py-10 text-center">
                            <AlertCircle className="size-5 text-muted-foreground" />
                            <div className="text-[13px] font-medium">{t('herdr.subagent.loadFailed')}</div>
                            <div className="text-[12px] text-muted-foreground">{phase.failed}</div>
                        </div>
                    )}
                    {phase === 'ready' && (
                        <div className="flex flex-col gap-3.5">
                            {items.map(item => (
                                <ChatItemView key={item.id} backend={backend} paneID={paneID} item={item} />
                            ))}
                            {running && <Loader2 className="mx-auto my-2 size-4 animate-spin text-muted-foreground" />}
                        </div>
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
