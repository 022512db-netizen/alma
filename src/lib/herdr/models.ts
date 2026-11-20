// herdr's view of a computer's terminals: workspaces, tabs, panes and the
// coding agents running in them, as /ws/herdr reports it. A port of the iOS
// client's AgentModels.swift; keep the two in step.

/* eslint-disable @typescript-eslint/no-explicit-any */
type Json = any;

export type AgentStatus = 'blocked' | 'working' | 'done' | 'idle' | 'unknown';

const STATUS_RANK: Record<AgentStatus, number> = { blocked: 0, done: 1, working: 2, idle: 3, unknown: 4 };

export function agentStatus(v: unknown): AgentStatus {
    return typeof v === 'string' && v in STATUS_RANK ? (v as AgentStatus) : 'unknown';
}

/** Lower sorts first: what needs the user comes before what doesn't. */
export function compareStatus(a: AgentStatus, b: AgentStatus): number {
    return STATUS_RANK[a] - STATUS_RANK[b];
}

export function statusNeedsYou(s: AgentStatus): boolean {
    return s === 'blocked' || s === 'done';
}

export interface HerdrWorkspace {
    id: string;
    label: string;
    tabCount: number;
}

export interface HerdrTab {
    id: string;
    workspaceID: string;
    number: number;
    label: string;
    agentStatus: AgentStatus;
}

export interface HerdrPane {
    id: string;
    workspaceID: string;
    tabID: string;
    cwd: string | null;
    agent: string | null;
    title: string | null;
    /**
     * What the session's latest turn was about, named by the host's tool
     * model. The terminal title is set once, from the session's first message.
     */
    turnTitle?: string | null;
    agentStatus: AgentStatus;
    sessionAgent: string | null;
    sessionKind: string | null;
    sessionID: string | null;
    /**
     * Lines herdr keeps above the screen. A full-screen app (Claude Code's
     * renderer) has none: it scrolls itself, on the wheel.
     */
    scrollback?: number | null;
}

export interface HerdrSnapshot {
    version: string | null;
    workspaces: HerdrWorkspace[];
    tabs: HerdrTab[];
    panes: HerdrPane[];
}

export const EMPTY_SNAPSHOT: HerdrSnapshot = { version: null, workspaces: [], tabs: [], panes: [] };

const str = (v: unknown): string | null => (typeof v === 'string' ? v : null);
const num = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);

function parseWorkspace(j: Json): HerdrWorkspace | null {
    const id = str(j?.workspace_id);
    if (!id) return null;
    return { id, label: str(j.label) ?? id, tabCount: num(j.tab_count) ?? 0 };
}

function parseTab(j: Json): HerdrTab | null {
    const id = str(j?.tab_id);
    const ws = str(j?.workspace_id);
    if (!id || !ws) return null;
    return { id, workspaceID: ws, number: num(j.number) ?? 0, label: str(j.label) ?? '', agentStatus: agentStatus(j.agent_status) };
}

function parsePane(j: Json): HerdrPane | null {
    const id = str(j?.pane_id);
    const ws = str(j?.workspace_id);
    const tab = str(j?.tab_id);
    if (!id || !ws || !tab) return null;
    return {
        id,
        workspaceID: ws,
        tabID: tab,
        cwd: str(j.cwd),
        agent: str(j.agent),
        title: str(j.terminal_title_stripped),
        turnTitle: str(j.turn_title),
        agentStatus: agentStatus(j.agent_status),
        sessionAgent: str(j.agent_session?.agent),
        sessionKind: str(j.agent_session?.kind),
        sessionID: str(j.agent_session?.value),
        scrollback: num(j.scroll?.max_offset_from_bottom),
    };
}

function compact<T>(list: unknown, parse: (j: Json) => T | null): T[] {
    return Array.isArray(list) ? list.map(parse).filter((x): x is T => x !== null) : [];
}

export function parseSnapshot(j: Json): HerdrSnapshot {
    return {
        version: str(j?.version),
        workspaces: compact(j?.workspaces, parseWorkspace),
        tabs: compact(j?.tabs, parseTab),
        panes: compact(j?.panes, parsePane),
    };
}

export function tabDisplayName(tab: HerdrTab): string {
    return tab.label || `Tab ${tab.number}`;
}

/** Whether the pane can be shown as a chat rather than a screen. */
export function paneHasChat(p: HerdrPane): boolean {
    return ((p.sessionAgent === 'claude' || p.sessionAgent === 'codex') && p.sessionKind === 'id') || (p.sessionAgent === 'pi' && p.sessionKind !== null);
}

/**
 * Whether the pane opens as a chat: one with a transcript, or an agent that
 * has one to come. A new agent writes no session until its first message,
 * so until then the chat waits, empty, with the composer to send that message.
 */
export function paneOpensAsChat(p: HerdrPane): boolean {
    return paneHasChat(p) || (!p.sessionID && AGENT_KINDS.some(a => a.kind === p.agent));
}

/**
 * Whether a message is a slash command the chat can't follow: pi and Codex
 * keep their commands out of the session, and most open a picker on the
 * terminal. A message that starts with a path isn't one.
 */
export function commandShowsOnScreen(p: HerdrPane, message: string): boolean {
    return (p.agent === 'pi' || p.agent === 'codex') && /^\/[a-z][\w:.-]*(\s|$)/i.test(message.trimStart());
}

/**
 * Claude Code's commands that become a turn, or start a new session, and so
 * always land in the transcript; the chat never stands in for them.
 */
// /new and /reset are Claude Code's names for /clear, which the new session's transcript records as /clear.
const CLAUDE_RECORDED_COMMANDS = new Set(['compact', 'clear', 'new', 'reset', 'init', 'review', 'security-review', 'pr-comments', 'exit', 'quit']);

/**
 * The slash command a message to Claude Code is ("status" for "/status"),
 * when it may be one Claude Code only shows on the terminal: /status, /cost
 * and /help write nothing to the transcript, so the chat would show nothing
 * at all for them.
 */
export function claudeLocalCommand(p: HerdrPane, message: string): string | null {
    if (p.agent !== 'claude') return null;
    const m = /^\/([a-z][\w:.-]*)(?:\s|$)/i.exec(message.trim());
    if (!m) return null;
    const name = m[1].toLowerCase();
    return CLAUDE_RECORDED_COMMANDS.has(name) ? null : name;
}

/** How often the chat shows `/name` as sent: in the transcript, or queued for the agent. */
export function commandCount(items: HerdrChatItem[], queued: HerdrQueuedMessage[], name: string): number {
    const sent = (text: string | null) => {
        const t = (text ?? '').trim().toLowerCase();
        return t === '/' + name || t.startsWith('/' + name + ' ') || t.startsWith('/' + name + '\n');
    };
    let n = 0;
    for (const item of items) if (!item.onTerminal && (item.kind === 'user' || (item.kind === 'notice' && item.command !== 'output')) && sent(item.text)) n++;
    for (const q of queued) if (sent(q.text)) n++;
    return n;
}

/** A command the chat shows itself, because the transcript never will. */
export interface LocalCommandEcho {
    id: string;
    name: string;
    text: string;
    /** The item it was sent after; null when the chat was empty. */
    afterID: string | null;
    /** commandCount when it was sent: once the transcript shows one more, the echo goes. */
    countAtSend: number;
    time: Date;
}

/** The items with the echoes still unaccounted for put in where they were sent. */
export function withCommandEchoes(items: HerdrChatItem[], queued: HerdrQueuedMessage[], echoes: LocalCommandEcho[]): HerdrChatItem[] {
    const shown = echoes.filter(e => commandCount(items, queued, e.name) <= e.countAtSend);
    if (!shown.length) return items;
    const out = [...items];
    for (const e of shown) {
        const item: HerdrChatItem = {
            id: e.id,
            kind: 'notice',
            text: e.text,
            from: null,
            summary: null,
            images: [],
            tool: null,
            queued: false,
            command: 'input',
            onTerminal: true,
            time: e.time,
        };
        let at = e.afterID === null ? 0 : out.findIndex(i => i.id === e.afterID) + 1;
        if (at === 0 && e.afterID !== null) at = out.length;
        // After any echo already there, so two in a row keep their order.
        while (at < out.length && out[at].onTerminal) at++;
        out.splice(at, 0, item);
    }
    return out;
}

/** Whether the computer can quit the agent and open its session again. */
export function paneCanRestart(p: HerdrPane): boolean {
    return paneHasChat(p) && p.agent !== null;
}

const capitalize = (s: string) => (s ? s.charAt(0).toUpperCase() + s.slice(1) : s);

/** The agent's name in a sentence ("Restart Claude"). */
export function paneAgentName(p: HerdrPane): string {
    const a = p.sessionAgent ?? p.agent;
    switch (a) {
        case 'claude':
            return 'Claude';
        case 'codex':
            return 'Codex';
        case 'pi':
            return 'pi';
        case null:
            return 'the agent';
        default:
            return capitalize(a);
    }
}

/** Short label of the agent for a row: Claude, Codex, pi, or the shell. */
export function paneAgentLabel(p: HerdrPane): string | null {
    if (!p.agent) return null;
    return paneAgentName(p);
}

export function paneDisplayName(p: HerdrPane): string {
    if (p.title) return p.title;
    if (p.agent) return capitalize(p.agent);
    if (p.cwd) return p.cwd.split('/').filter(Boolean).pop() ?? p.cwd;
    return p.id;
}

/** The working folder with the home folder as ~, on macOS or Linux hosts. */
export function shortCwd(cwd: string | null): string | null {
    if (!cwd) return null;
    const m = /^\/(?:Users|home)\/[^/]+(\/.*)?$/.exec(cwd);
    if (m) return '~' + (m[1] ?? '');
    if (cwd === '/root' || cwd.startsWith('/root/')) return '~' + cwd.slice('/root'.length);
    return cwd;
}

export const snapshotTabs = (s: HerdrSnapshot, workspaceID: string) => s.tabs.filter(t => t.workspaceID === workspaceID);
export const snapshotPanes = (s: HerdrSnapshot, tabID: string) => s.panes.filter(p => p.tabID === tabID);
export const findPane = (s: HerdrSnapshot, id: string) => s.panes.find(p => p.id === id) ?? null;
export const findTab = (s: HerdrSnapshot, id: string) => s.tabs.find(t => t.id === id) ?? null;
export const findWorkspace = (s: HerdrSnapshot, id: string) => s.workspaces.find(w => w.id === id) ?? null;

/** What to call a pane: its tab's name, as the tab list shows it. */
export function paneName(s: HerdrSnapshot, p: HerdrPane): string {
    const tab = findTab(s, p.tabID);
    return tab ? tabDisplayName(tab) : paneDisplayName(p);
}

const GENERIC_LABEL = /^(\d+|tab \d+)$/i;
const GENERIC_TITLE = /^(claude( code)?|codex|pi|zsh|bash|fish|sh|~.*|\/.*)$/i;

/**
 * What a conversation is about: the tab's name when someone gave it one,
 * else the topic the agent puts in the terminal title, else the tab's
 * number.
 */
export function conversationTitle(s: HerdrSnapshot, p: HerdrPane): string {
    const tab = findTab(s, p.tabID);
    const label = tab?.label.trim() ?? '';
    if (label && !GENERIC_LABEL.test(label)) return label;
    // Claude Code leads its title with a spinner glyph.
    const title = p.title?.replace(/^[^\p{L}\p{N}]+/u, '').trim() ?? '';
    if (title && !GENERIC_TITLE.test(title)) return title;
    return tab ? tabDisplayName(tab) : paneDisplayName(p);
}

/** What the latest turn was about, when it says more than the row's title already does. */
export function latestTask(p: HerdrPane, title: string): string | null {
    const turn = p.turnTitle?.trim();
    return turn && turn !== title ? turn : null;
}

/** Agents waiting on the user, most urgent first. */
export function needsYou(s: HerdrSnapshot): HerdrPane[] {
    return stableSorted(
        s.panes.filter(p => p.agent !== null && statusNeedsYou(p.agentStatus)),
        (a, b) => compareStatus(a.agentStatus, b.agentStatus) < 0
    );
}

/** The pane a tab shows: the one with an agent, else the first. */
export function primaryPane(s: HerdrSnapshot, tab: HerdrTab): HerdrPane | null {
    const panes = snapshotPanes(s, tab.id);
    return panes.find(p => p.agent !== null) ?? panes[0] ?? null;
}

export type AgentSort = 'herdr' | 'status' | 'name';

export function stableSorted<T>(items: T[], less: (a: T, b: T) => boolean): T[] {
    return items
        .map((element, offset) => ({ element, offset }))
        .sort((a, b) => (less(a.element, b.element) ? -1 : less(b.element, a.element) ? 1 : a.offset - b.offset))
        .map(x => x.element);
}

const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' }) < 0;

function workspaceStatus(s: HerdrSnapshot, ws: HerdrWorkspace): AgentStatus {
    let best: AgentStatus = 'unknown';
    for (const p of s.panes) if (p.workspaceID === ws.id && compareStatus(p.agentStatus, best) < 0) best = p.agentStatus;
    return best;
}

export function sortedWorkspaces(s: HerdrSnapshot, sort: AgentSort): HerdrWorkspace[] {
    switch (sort) {
        case 'herdr':
            return s.workspaces;
        case 'status':
            return stableSorted(s.workspaces, (a, b) => compareStatus(workspaceStatus(s, a), workspaceStatus(s, b)) < 0);
        case 'name':
            return stableSorted(s.workspaces, (a, b) => byName(a.label, b.label));
    }
}

export function sortedTabs(s: HerdrSnapshot, ws: HerdrWorkspace, sort: AgentSort): HerdrTab[] {
    const tabs = snapshotTabs(s, ws.id);
    switch (sort) {
        case 'herdr':
            return tabs;
        case 'status':
            return stableSorted(tabs, (a, b) => compareStatus(a.agentStatus, b.agentStatus) < 0);
        case 'name':
            return stableSorted(tabs, (a, b) => byName(tabDisplayName(a), tabDisplayName(b)));
    }
}

/**
 * `items` with the one named `moved` put at `offset` among those that are
 * `inGroup`, the rest left where they are. The offset counts as herdr's
 * tab.move counts it: before the item is taken out.
 */
export function moving<T>(moved: string, offset: number, items: T[], id: (t: T) => string, inGroup: (t: T) => boolean): T[] {
    const group = items.filter(inGroup);
    const from = group.findIndex(t => id(t) === moved);
    if (from < 0) return items;
    const [item] = group.splice(from, 1);
    group.splice(Math.min(Math.max(offset > from ? offset - 1 : offset, 0), group.length), 0, item);
    let i = 0;
    return items.map(t => (inGroup(t) ? group[i++] : t));
}

/**
 * Where tab.move should put `moved` so it lands as it does in `order`, the
 * order the list shows: before the next one shown, or after the one before
 * it. `all` is every tab of the space in herdr's order, shown or not. null
 * when the order shown is the one it already has.
 */
export function tabMoveOffset(all: string[], moved: string, order: string[]): number | null {
    const at = order.indexOf(moved);
    const from = all.indexOf(moved);
    if (at < 0 || from < 0) return null;
    const before = all.filter(id => order.includes(id));
    if (before.every((id, i) => id === order[i])) return null;
    const next = order[at + 1];
    const prev = order[at - 1];
    const offset = next !== undefined ? all.indexOf(next) : prev !== undefined ? all.indexOf(prev) + 1 : -1;
    return offset < 0 ? null : offset;
}

// MARK: - Chat

export interface HerdrImage {
    url: string;
}

export interface HerdrToolCall {
    id: string;
    name: string;
    summary: string | null;
    input: Record<string, Json>;
    result: string | null;
    resultImages: HerdrImage[];
    isError: boolean;
    done: boolean;
}

/** `recap`: Claude Code's summary of where an idle session stands, written when the user comes back. */
/** `teammate`: a message an agent-teams teammate sent to this (lead) session. */
export type ChatItemKind = 'user' | 'assistant' | 'thinking' | 'tool' | 'notice' | 'recap' | 'teammate';

export interface HerdrChatItem {
    id: string;
    kind: ChatItemKind;
    text: string | null;
    /** `teammate`: who sent it. */
    from: string | null;
    /** `teammate`: the sender's one-line summary, if any. */
    summary: string | null;
    images: HerdrImage[];
    tool: HerdrToolCall | null;
    /** Sent while the agent worked, taken in mid-turn. */
    queued: boolean;
    /** `notice`: a slash command the agent ran itself (`input`), or what it printed (`output`). */
    command?: 'input' | 'output';
    /** A command the chat put in itself: Claude Code showed it on the terminal and kept nothing of it. */
    onTerminal?: boolean;
    time: Date | null;
}

export interface HerdrQueuedMessage {
    id: string;
    text: string;
}

export interface HerdrChatPage {
    items: HerdrChatItem[];
    start: number;
    end: number;
}

const KINDS = new Set<ChatItemKind>(['user', 'assistant', 'thinking', 'tool', 'notice', 'recap', 'teammate']);

function parseImage(j: Json): HerdrImage | null {
    const url = str(j?.url);
    return url ? { url } : null;
}

function parseTool(j: Json): HerdrToolCall | null {
    const id = str(j?.id);
    const name = str(j?.name);
    if (!id || !name) return null;
    return {
        id,
        name,
        summary: str(j.summary),
        input: j.input && typeof j.input === 'object' && !Array.isArray(j.input) ? j.input : {},
        result: str(j.result),
        resultImages: compact(j.result_images, parseImage),
        isError: j.is_error === true,
        done: j.done === true,
    };
}

export function parseChatItem(j: Json): HerdrChatItem | null {
    const id = str(j?.id);
    const kind = str(j?.kind);
    if (!id || !kind || !KINDS.has(kind as ChatItemKind)) return null;
    const t = str(j.time);
    const time = t ? new Date(t) : null;
    return {
        id,
        kind: kind as ChatItemKind,
        text: str(j.text),
        from: str(j.from),
        summary: str(j.summary),
        images: compact(j.images, parseImage),
        tool: j.tool ? parseTool(j.tool) : null,
        queued: j.queued === true,
        command: j.command === 'input' || j.command === 'output' ? j.command : undefined,
        time: time && !Number.isNaN(time.getTime()) ? time : null,
    };
}

export function parseQueued(j: Json): HerdrQueuedMessage[] {
    return compact(j, (q: Json) => {
        const id = str(q?.id);
        const text = str(q?.text);
        return id && text !== null ? { id, text } : null;
    });
}

/** What a Claude Code session runs on, as the computer reads it from the transcript (`readAgentSettings` in electron/herdr/transcript.ts). */
export interface HerdrAgentSettings {
    /** A model ID ("claude-opus-5-5") or the name `/model` printed ("Opus 5.5"). */
    model: string | null;
    effort: string | null;
    cwd: string | null;
    gitBranch: string | null;
    permissionMode: string | null;
    contextTokens: number | null;
}

/** Null when the computer sent nothing; a field an older Alma doesn't send is null. */
export function parseAgentSettings(j: Json): HerdrAgentSettings | null {
    if (!j || typeof j !== 'object') return null;
    const s = (v: unknown) => str(v)?.trim() || null;
    const tokens = num(j.contextTokens);
    return {
        model: s(j.model),
        effort: s(j.effort),
        cwd: s(j.cwd),
        gitBranch: s(j.gitBranch),
        permissionMode: s(j.permissionMode),
        contextTokens: tokens !== null && tokens > 0 ? tokens : null,
    };
}

const RE_CLAUDE_MODEL = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?(\[1m\])?$/i;

/** "claude-opus-5-5" reads "Opus 5.5"; a name, or another provider's ID, stays as it is. */
export function modelDisplayName(model: string): string {
    const m = RE_CLAUDE_MODEL.exec(model.trim());
    if (!m) return model.trim();
    const version = [m[2], m[3]].filter(Boolean).join('.');
    return `${m[1][0].toUpperCase()}${m[1].slice(1).toLowerCase()} ${version}${m[4] ? ' (1M)' : ''}`;
}

/** A folder with the home folder as `~`. */
export function abbreviateHome(dir: string, home: string | null): string {
    if (!home) return dir;
    const h = home.replace(/[\\/]+$/, '');
    if (!h) return dir;
    if (dir === h) return '~';
    if (dir.startsWith(h) && (dir[h.length] === '/' || dir[h.length] === '\\')) return '~' + dir.slice(h.length);
    return dir;
}

/** A path cut in the middle to about `max` characters, keeping its start and its last folder. */
export function truncateMiddle(text: string, max: number): string {
    if (text.length <= max) return text;
    const keepEnd = Math.ceil((max - 1) * 0.6);
    const keepStart = max - 1 - keepEnd;
    return text.slice(0, keepStart) + '…' + text.slice(text.length - keepEnd);
}

/** 1234 → "1.2k", 135278 → "135k", 1_200_000 → "1.2M". */
export function compactTokens(n: number): string {
    if (n < 1000) return String(Math.round(n));
    if (n < 10_000) return `${(n / 1000).toFixed(1).replace(/\.0$/, '')}k`;
    if (n < 1_000_000) return `${Math.round(n / 1000)}k`;
    return `${(n / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`;
}

export function parseChatPage(j: Json): HerdrChatPage | null {
    const start = num(j?.start);
    const end = num(j?.end);
    if (start === null || end === null) return null;
    return { items: compact(j.items, parseChatItem), start, end };
}

export const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'heic']);

/** The backend path for an image the chat refers to: its own `/api/…` URL, or a file on the host. */
export function mediaPath(ref: string): string {
    if (ref.startsWith('/api/')) return ref;
    return `/api/herdr/file?path=${encodeURIComponent(ref)}`;
}

export type NoticeEventState = 'done' | 'failed' | 'waiting' | 'stopped' | 'other';

/** A notice Claude Code writes about work it set going: `Agent "w36" finished`, `Background command "e2e" completed (exit code 0)`. */
export interface NoticeEvent {
    subject: 'command' | 'agent' | 'monitor' | 'task';
    name: string;
    state: NoticeEventState;
    /** A command's exit code, when the notice gives one. */
    exitCode: number | null;
    /** What the notice said after the name, for a state it doesn't name in a word we know. */
    rest: string;
}

const NOTICE_SUBJECTS: Record<string, NoticeEvent['subject']> = {
    'background command': 'command',
    command: 'command',
    agent: 'agent',
    subagent: 'agent',
    monitor: 'monitor',
    task: 'task',
    'background task': 'task',
    workflow: 'task',
};

export function noticeEvent(text: string): NoticeEvent | null {
    const m = /^\s*(background command|background task|command|subagent|agent|monitor|task|workflow)\s+"([^"\n]+)"\s+([^\n]+?)\s*$/i.exec(text);
    if (!m) return null;
    const rest = m[3].replace(/\.$/, '');
    const code = /exit code (-?\d+)/i.exec(rest);
    const exitCode = code ? Number(code[1]) : null;
    let state: NoticeEventState = 'other';
    if (exitCode !== null) state = exitCode === 0 ? 'done' : 'failed';
    else if (/\b(fail|error|crash)/i.test(rest)) state = 'failed';
    else if (/\bwaiting\b/i.test(rest)) state = 'waiting';
    else if (/\b(stopped|killed|cancel+ed|interrupted|timed out)\b/i.test(rest)) state = 'stopped';
    else if (/^(has )?(finished|completed|succeeded|done)\b/i.test(rest)) state = 'done';
    return { subject: NOTICE_SUBJECTS[m[1].toLowerCase()], name: m[2].trim(), state, exitCode, rest };
}

/**
 * Absolute image paths mentioned in a piece of text, for showing screenshots an agent talks about.
 * A path may follow any punctuation ("全开：/tmp/a.png") but not a word or another path, and "//"
 * is a URL's, not a path; CJK punctuation ends one.
 */
export function imagePathsIn(text: string): string[] {
    const re = /(?:^|[^A-Za-z0-9_./~\\-])(~?\/(?!\/)[^\s`)\]"'<>，。；、！？）」》]+\.(?:png|jpe?g|gif|webp|heic))(?![A-Za-z0-9_-]|\.[A-Za-z0-9])/gi;
    const seen = new Set<string>();
    const out: string[] = [];
    for (const m of text.matchAll(re)) {
        if (!seen.has(m[1])) {
            seen.add(m[1]);
            out.push(m[1]);
        }
    }
    return out;
}

/**
 * The prompt Claude Code suggests next. It draws it as dim text on an empty
 * prompt line (`❯ ` then SGR 2), which the transcript never sees.
 */
export function claudeSuggestion(ansi: string): string | null {
    const lines = ansi.split(/\r?\n|\r/).reverse();
    for (const line of lines) {
        if (!(line.startsWith('❯ ') || line.startsWith('❯ '))) continue;
        const rest = line.slice(2);
        // Only dim text: anything the user typed draws in plain colors.
        // eslint-disable-next-line no-control-regex
        const m = /^(?:\x1b\[0m)?\x1b\[2m([^\x1b]+)\x1b\[0m\s*$/.exec(rest);
        if (!m) return null;
        const text = m[1].trim();
        return text || null;
    }
    return null;
}

const SPINNERS = new Set(['·', '✢', '✳', '✶', '✻', '✽', '*', '•']);

export interface AgentStatusLine {
    text: string;
    /** The agent's own counter in brackets ("3m 12s"): how long this step has run. */
    elapsedMs: number | null;
    /** Counters in brackets: the spinner is running, not a finished turn's summary. */
    live: boolean;
}

/** "1h 2m 3s" / "45s" at the start of the counters, in ms. */
function counterMs(counters: string): number | null {
    const m = /^\s*(?:(\d+)h\s*)?(?:(\d+)m\s*)?(?:(\d+)s)?/.exec(counters);
    if (!m || (!m[1] && !m[2] && !m[3])) return null;
    return ((Number(m[1] ?? 0) * 60 + Number(m[2] ?? 0)) * 60 + Number(m[3] ?? 0)) * 1000;
}

/**
 * The line a working agent shows above its input box: Claude Code's spinner
 * ("✽ Compacting conversation… (40s · ↓ 2.6k tokens)", "✻ Waiting for 3
 * background agents to finish") or Codex's "• Working (12s • esc to
 * interrupt)", the text without the counters, which the bar shows itself.
 * Compaction, hooks and waiting on agents leave no transcript item, so this
 * is the only place they show. Same rules as the iOS AgentStatusLine.
 */
export function agentStatusLine(screen: string): AgentStatusLine | null {
    const edge = /^[│\s\u00a0]+|[│\s\u00a0]+$/g;
    const lines = screen.split(/\r?\n|\r/).map(raw => {
        // herdr's side panel sits to the right of a │ on the same rows.
        const line = raw.replace(edge, '');
        return line.split('│', 1)[0].replace(edge, '');
    });
    let input = -1;
    for (let i = lines.length - 1; i >= 0; i--) {
        if (lines[i].startsWith('❯') || lines[i].startsWith('›')) {
            input = i;
            break;
        }
    }
    if (input < 0) return null;
    for (const line of lines.slice(Math.max(0, input - 8), input).reverse()) {
        if (!line || line.startsWith('⎿') || [...line].every(c => '─━═╭╮╰╯'.includes(c))) continue;
        const glyph = [...line][0];
        if (!SPINNERS.has(glyph)) return null;
        let text = line.slice(glyph.length).trim();
        // Codex draws its output with the same bullet; only its status line can be interrupted.
        if (glyph === '•' && !text.includes('interrupt')) return null;
        // Whatever box drawing shares the row (a rule, a panel's border) is not the status.
        text = text.replace(/\s*[\u2500-\u257f].*$/, '');
        // Cells of earlier frames can linger on the row ("… (4s · ↓ 145 tokens)    22985   else {"):
        // the status ends at its counters, or at a wide gap.
        const closed = /\([^()]*(?:\d+s|interrupt|tokens)[^()]*\)/.exec(text);
        if (closed) text = text.slice(0, closed.index + closed[0].length);
        text = text.split(/\s{3,}/)[0];
        // The counters in brackets, cut off at the edge when the pane is narrow.
        let elapsedMs: number | null = null;
        let live = false;
        const m = /\s*\(([^()]*)\)?\s*$/.exec(text);
        if (m && /\d+s|interrupt|tokens/.test(m[1] ?? '')) {
            text = text.slice(0, m.index);
            elapsedMs = counterMs(m[1] ?? '');
            live = true;
        }
        return text ? { text, elapsedMs, live } : null;
    }
    return null;
}

/** An agent a new tab can start; the value is its command. */
export type AgentKind = 'claude' | 'codex' | 'pi';

export const AGENT_KINDS: { kind: AgentKind; title: string }[] = [
    { kind: 'claude', title: 'Claude Code' },
    { kind: 'codex', title: 'Codex' },
    { kind: 'pi', title: 'pi' },
];

export function restartErrorMessage(code: string | null | undefined, detail: string | null | undefined, name: string): string {
    switch (code) {
        case 'quit_timeout':
            return `${name} wouldn't quit, even when it was killed.`;
        case 'start_failed':
            return `${name} quit but didn't open again` + (detail ? `: ${detail}` : '.');
        case 'no_agent_session':
            return `${name} has no session to open again yet.`;
        case 'unsupported_agent':
            return `${name} can't be restarted from here.`;
        case 'pane_not_found':
            return 'This pane is no longer open.';
        default:
            return detail || "The restart didn't work.";
    }
}

/** The first string found under `key` anywhere in a value. */
export function firstString(key: string, value: Json): string | null {
    if (Array.isArray(value)) {
        for (const v of value) {
            const s = firstString(key, v);
            if (s) return s;
        }
        return null;
    }
    if (value && typeof value === 'object') {
        if (typeof value[key] === 'string') return value[key];
        for (const v of Object.values(value)) {
            const s = firstString(key, v);
            if (s) return s;
        }
    }
    return null;
}
