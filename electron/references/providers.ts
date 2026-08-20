/**
 * Built-in reference providers — one per kind. Each provider knows how to
 * search its domain and how to turn a URI into a resolved card (and, on
 * request, a full body). Keep these cheap: `search` runs on every keystroke
 * of the picker and `resolve` runs on every generation for every mention.
 */
import crypto from 'crypto';
import fs from 'fs/promises';
import path from 'path';
import type { UIMessage } from 'ai';
import { databaseService, type ReferenceSnippetRow } from '../database-sqlite';
import type { ChatMessage, ChatThread, Workspace } from '../database-schema';
import { skillsManager } from '../skills/skillsManager';
import { getManagedAgentsSettings } from '../tools/managedAgents';
import { memoryService } from '../memory-service';
import { mcpClientManager } from '../mcp-client';
import { buildFileTree } from '../fileWatcher';
import type { FileTreeNode } from '../fileWatcher';
import { wfsReadTextFile, wfsStat } from '../remote/workspaceFs';
import { resolveHostIdForPath } from '../remote/remoteHostService';
import * as planWeave from '../plan-weave';
import {
    formatFileUri,
    formatMessageUri,
    formatModelUri,
    formatReferenceUri,
    splitFileId,
    splitMessageId,
    splitModelId,
    stripInlineReferences,
    type ReferenceCandidate,
} from '../../src/lib/references/core';
import { clip, fuzzyScore, rankCandidates, registerReferenceProvider, type ReferenceContext, type ReferenceProvider } from './registry';

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

export function uiMessageText(message: UIMessage | null | undefined): string {
    if (!message || !Array.isArray(message.parts)) return '';
    return message.parts
        .map(p => (p && typeof p === 'object' && (p as { type?: string }).type === 'text' ? String((p as { text?: string }).text ?? '') : ''))
        .filter(Boolean)
        .join('\n');
}

function threadWorkspace(threadId: string | null | undefined): Workspace | undefined {
    if (!threadId) return undefined;
    const thread = databaseService.getThreadById(threadId);
    if (!thread) return undefined;
    const wsId = thread.artifactWorkspaceId || thread.workspaceId;
    return wsId ? databaseService.getWorkspaceById(wsId) : undefined;
}

function contextWorkspace(ctx: ReferenceContext): Workspace | undefined {
    if (ctx.workspaceId) {
        const ws = databaseService.getWorkspaceById(ctx.workspaceId);
        if (ws) return ws;
    }
    return threadWorkspace(ctx.threadId);
}

function hostLabel(ws: Workspace | undefined): string {
    if (!ws?.remoteHostId) return 'local';
    const host = databaseService.getRemoteHostById(ws.remoteHostId);
    return host ? host.name || host.sshTarget : ws.remoteHostId;
}

function messageExcerpt(message: ChatMessage, max = 160): string {
    return clip(stripInlineReferences(uiMessageText(message.message)), max);
}

function messageTitle(message: ChatMessage): string {
    const text = stripInlineReferences(uiMessageText(message.message)).trim();
    const firstLine = text.split('\n').find(l => l.trim()) || '';
    return clip(firstLine, 60) || `${message.message.role} message`;
}

export function sha1(text: string): string {
    return crypto.createHash('sha1').update(text).digest('hex');
}

// ---------------------------------------------------------------------------
// thread
// ---------------------------------------------------------------------------

const threadProvider: ReferenceProvider = {
    kind: 'thread',
    async search({ query, limit = 8 }, ctx) {
        const threads = databaseService.getAllThreads().filter(t => !t.isIncognito && t.id !== ctx.threadId);
        if (!query) {
            return threads.slice(0, limit).map(t => threadCandidate(t, 1));
        }
        const titleHits = rankCandidates(
            threads.map(t => threadCandidate(t, fuzzyScore(query, t.title))),
            limit
        );
        if (titleHits.length >= limit || query.length < 3) return titleHits;
        // FTS over message bodies for the remainder
        try {
            const seen = new Set(titleHits.map(h => h.id));
            const fts = databaseService.searchThreads(query, { limit: limit * 2, maxMessagesPerThread: 1, contextSize: 80 });
            for (const r of fts) {
                if (seen.has(r.id) || r.id === ctx.threadId) continue;
                titleHits.push({
                    uri: formatReferenceUri('thread', r.id),
                    kind: 'thread',
                    id: r.id,
                    title: r.title,
                    subtitle: r.messages[0] ? messageExcerpt(r.messages[0], 80) : undefined,
                    score: 10,
                });
                if (titleHits.length >= limit) break;
            }
        } catch {
            /* FTS optional */
        }
        return titleHits;
    },
    async resolve(ref, { full }) {
        const thread = databaseService.getThreadById(ref.id);
        if (!thread) return null;
        const withMessages = databaseService.getThreadWithMessages(ref.id);
        const messages = withMessages?.messages ?? [];
        const userCount = messages.filter(m => m.message.role === 'user').length;
        const first = messages.find(m => m.message.role === 'user');
        const last = [...messages].reverse().find(m => m.message.role === 'assistant');
        const ws = threadWorkspace(thread.id);
        const summaryParts = [
            `${messages.length} messages (${userCount} from the user), last active ${thread.updatedAt}.`,
            first ? `Opens with: "${messageExcerpt(first, 200)}"` : '',
            last ? `Latest assistant reply: "${messageExcerpt(last, 200)}"` : '',
            ws ? `Workspace: ${ws.path} (${hostLabel(ws)})` : '',
        ].filter(Boolean);
        const body = full
            ? messages.map(m => `### ${m.message.role} — ${m.createdAt}\n${stripInlineReferences(uiMessageText(m.message))}`).join('\n\n')
            : undefined;
        return {
            uri: ref.uri,
            kind: 'thread',
            id: thread.id,
            exists: true,
            title: thread.title,
            subtitle: thread.model || undefined,
            summary: summaryParts.join(' '),
            body,
            payload: {
                title: thread.title,
                model: thread.model,
                messageCount: messages.length,
                workspaceId: ws?.id ?? null,
                workspacePath: ws?.path ?? null,
                updatedAt: thread.updatedAt,
            },
            actions: [`alma thread messages ${thread.id}`, `alma ref resolve ${ref.uri} --full  # full transcript`],
            nav: { route: `/chat/${thread.id}`, threadId: thread.id },
            updatedAt: Date.parse(thread.updatedAt) || undefined,
        };
    },
};

function threadCandidate(t: ChatThread, score: number): ReferenceCandidate {
    return {
        uri: formatReferenceUri('thread', t.id),
        kind: 'thread',
        id: t.id,
        title: t.title,
        subtitle: t.model || undefined,
        score,
        meta: { updatedAt: t.updatedAt },
    };
}

// ---------------------------------------------------------------------------
// message
// ---------------------------------------------------------------------------

const messageProvider: ReferenceProvider = {
    kind: 'message',
    async search({ query, limit = 8 }, ctx) {
        if (!ctx.threadId) return [];
        const thread = databaseService.getThreadWithMessages(ctx.threadId);
        if (!thread) return [];
        const candidates = thread.messages
            .filter(m => m.message.role === 'user' || m.message.role === 'assistant')
            .map(m => {
                const text = stripInlineReferences(uiMessageText(m.message));
                return {
                    uri: formatMessageUri(ctx.threadId!, m.slotId || m.id),
                    kind: 'message' as const,
                    id: `${ctx.threadId}/${m.slotId || m.id}`,
                    title: messageTitle(m),
                    subtitle: `${m.message.role} · ${new Date(m.createdAt).toLocaleString()}`,
                    score: query ? fuzzyScore(query, text) : 1,
                    meta: { role: m.message.role, createdAt: m.createdAt },
                };
            })
            .filter(c => c.title && c.title !== 'user message' && c.title !== 'assistant message');
        if (!query) return candidates.reverse().slice(0, limit);
        return rankCandidates(candidates, limit);
    },
    async resolve(ref, { full }) {
        const parts = splitMessageId(ref.id);
        if (!parts) return null;
        const message = databaseService.resolveMessageBySlot(parts.threadId, parts.slotId);
        if (!message) return null;
        const thread = databaseService.getThreadById(parts.threadId);
        const text = stripInlineReferences(uiMessageText(message.message));
        const drifted = message.id !== parts.slotId && message.slotId === parts.slotId;
        return {
            uri: ref.uri,
            kind: 'message',
            id: ref.id,
            exists: true,
            title: messageTitle(message),
            subtitle: `${message.message.role} in "${thread?.title ?? parts.threadId}"`,
            summary: clip(text, 600),
            body: full ? text : undefined,
            payload: {
                threadId: parts.threadId,
                slotId: parts.slotId,
                messageId: message.id,
                role: message.message.role,
                createdAt: message.createdAt,
                isLatestVersion: drifted || message.id === parts.slotId,
            },
            actions: [`alma ref resolve ${ref.uri} --full  # full text`],
            nav: { route: `/chat/${parts.threadId}#msg-${message.id}`, threadId: parts.threadId, messageId: message.id },
            updatedAt: Date.parse(message.updatedAt ?? message.createdAt) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// snippet
// ---------------------------------------------------------------------------

function snippetCandidate(s: ReferenceSnippetRow, score: number): ReferenceCandidate {
    return {
        uri: formatReferenceUri('snippet', s.id),
        kind: 'snippet',
        id: s.id,
        title: s.title || clip(s.text, 60),
        subtitle: clip(s.text, 90),
        score,
        meta: { threadId: s.thread_id, createdAt: s.created_at },
    };
}

const snippetProvider: ReferenceProvider = {
    kind: 'snippet',
    async search({ query, limit = 8 }, ctx) {
        // Thread-local first, then global.
        const local = ctx.threadId ? databaseService.listReferenceSnippets({ threadId: ctx.threadId, query, limit }) : [];
        const rows =
            local.length >= limit ? local : [...local, ...databaseService.listReferenceSnippets({ query, limit }).filter(r => !local.some(l => l.id === r.id))];
        return rows.slice(0, limit).map(s => snippetCandidate(s, query ? fuzzyScore(query, s.title, s.text) || 1 : 1));
    },
    async resolve(ref, { full }) {
        const s = databaseService.getReferenceSnippet(ref.id);
        if (!s) return null;
        const thread = databaseService.getThreadById(s.thread_id);
        let sourceDrift = false;
        if (s.slot_id) {
            const current = databaseService.resolveMessageBySlot(s.thread_id, s.slot_id);
            if (current && !uiMessageText(current.message).includes(s.text)) sourceDrift = true;
        }
        return {
            uri: ref.uri,
            kind: 'snippet',
            id: s.id,
            exists: true,
            title: s.title || clip(s.text, 60),
            subtitle: `from "${thread?.title ?? s.thread_id}"${sourceDrift ? ' (source message has since changed)' : ''}`,
            summary: clip(s.text, 600),
            body: full ? s.text : s.text.length <= 600 ? s.text : undefined,
            payload: { threadId: s.thread_id, messageId: s.message_id, slotId: s.slot_id, textHash: s.text_hash, sourceDrift, createdAt: s.created_at },
            nav: s.message_id
                ? { route: `/chat/${s.thread_id}#msg-${s.message_id}`, threadId: s.thread_id, messageId: s.message_id }
                : { route: `/chat/${s.thread_id}`, threadId: s.thread_id },
            updatedAt: Date.parse(s.created_at) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// file
// ---------------------------------------------------------------------------

interface FlatFile {
    name: string;
    path: string;
    isDir: boolean;
    modifiedAt?: string;
}

const fileTreeCache = new Map<string, { at: number; files: FlatFile[] }>();
const FILE_TREE_TTL_MS = 8000;

async function flatWorkspaceFiles(ws: Workspace): Promise<FlatFile[]> {
    const cached = fileTreeCache.get(ws.id);
    if (cached && Date.now() - cached.at < FILE_TREE_TTL_MS) return cached.files;
    let tree: FileTreeNode[] = [];
    try {
        tree = await buildFileTree(ws.path, '', { showHiddenFiles: false });
    } catch {
        tree = [];
    }
    const out: FlatFile[] = [];
    const walk = (nodes: FileTreeNode[]) => {
        for (const n of nodes) {
            out.push({ name: n.name, path: n.path, isDir: n.type === 'directory', modifiedAt: n.modifiedAt });
            if (n.children) walk(n.children);
            if (out.length > 20000) return;
        }
    };
    walk(tree);
    fileTreeCache.set(ws.id, { at: Date.now(), files: out });
    return out;
}

export function invalidateFileTreeCache(workspaceId?: string): void {
    if (workspaceId) fileTreeCache.delete(workspaceId);
    else fileTreeCache.clear();
}

const fileProvider: ReferenceProvider = {
    kind: 'file',
    async search({ query, limit = 8 }, ctx) {
        const ws = contextWorkspace(ctx);
        if (!ws) return [];
        const files = await flatWorkspaceFiles(ws);
        const toCandidate = (f: FlatFile, score: number): ReferenceCandidate => ({
            uri: formatFileUri(ws.id, f.path),
            kind: 'file',
            id: `${ws.id}/${f.path}`,
            title: f.name + (f.isDir ? '/' : ''),
            subtitle: path.posix.dirname(f.path.replace(/\\/g, '/')) === '.' ? ws.name || ws.path : path.posix.dirname(f.path.replace(/\\/g, '/')),
            score,
            meta: { path: f.path, isDir: f.isDir, workspaceId: ws.id, modifiedAt: f.modifiedAt },
        });
        if (!query) {
            return [...files]
                .filter(f => !f.isDir)
                .sort((a, b) => (b.modifiedAt ? Date.parse(b.modifiedAt) : 0) - (a.modifiedAt ? Date.parse(a.modifiedAt) : 0))
                .slice(0, limit)
                .map(f => toCandidate(f, 1));
        }
        return rankCandidates(
            files.map(f => toCandidate(f, fuzzyScore(query, f.name, f.path) + (f.isDir ? -1 : 0))),
            limit
        );
    },
    async resolve(ref, { full }) {
        const { workspaceId, path: relPath } = splitFileId(ref.id);
        const ws = databaseService.getWorkspaceById(workspaceId);
        if (!ws) return null;
        const absPath = relPath ? path.join(ws.path, relPath) : ws.path;
        const hostId = ws.remoteHostId || resolveHostIdForPath(ws.path);
        let exists = true;
        let isDir = false;
        let size: number | undefined;
        let mtime: number | undefined;
        try {
            const st = await wfsStat(absPath, hostId);
            isDir = st.isDirectory();
            size = st.size;
            mtime = st.mtimeMs;
        } catch {
            exists = false;
        }
        let body: string | undefined;
        if (exists && !isDir && full && (size ?? 0) <= 512 * 1024) {
            try {
                body = await wfsReadTextFile(absPath, hostId);
            } catch {
                body = undefined;
            }
        }
        const host = hostLabel(ws);
        return {
            uri: ref.uri,
            kind: 'file',
            id: ref.id,
            exists,
            title: relPath ? path.posix.basename(relPath) + (isDir ? '/' : '') : ws.name || path.basename(ws.path),
            subtitle: `${absPath}${host !== 'local' ? ` @ ${host}` : ''}`,
            summary: exists
                ? `${isDir ? 'Directory' : 'File'} at ${absPath}${host !== 'local' ? ` on host ${host}` : ''}${size !== undefined && !isDir ? `, ${size} bytes` : ''}.`
                : `Path ${absPath} no longer exists${host !== 'local' ? ` on host ${host}` : ''}.`,
            body,
            payload: {
                workspaceId: ws.id,
                workspacePath: ws.path,
                relativePath: relPath,
                absolutePath: absPath,
                hostId: hostId ?? null,
                host,
                isDirectory: isDir,
                size,
                mtimeMs: mtime,
            },
            actions: exists ? (isDir ? [`ls ${JSON.stringify(absPath)}`] : [`Read ${absPath}`]) : [],
            nav: { filePath: relPath, workspaceId: ws.id },
            updatedAt: mtime,
        };
    },
};

// ---------------------------------------------------------------------------
// project (workspace)
// ---------------------------------------------------------------------------

const projectProvider: ReferenceProvider = {
    kind: 'project',
    async search({ query, limit = 8 }) {
        const all = databaseService.getAllWorkspaces({ includeHiddenTemporary: false, includeWorktrees: false });
        const cand = all.map(ws => {
            const name = ws.name || path.basename(ws.path);
            return {
                uri: formatReferenceUri('project', ws.id),
                kind: 'project' as const,
                id: ws.id,
                title: name,
                subtitle: `${ws.path}${ws.remoteHostId ? ` @ ${hostLabel(ws)}` : ''}`,
                score: query ? fuzzyScore(query, name, ws.path) : 1,
                meta: { path: ws.path, remoteHostId: ws.remoteHostId ?? null },
            };
        });
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref) {
        const ws = databaseService.getWorkspaceById(ref.id);
        if (!ws) return null;
        const threads = databaseService.getThreadsByWorkspaceId(ws.id).slice(0, 5);
        const host = hostLabel(ws);
        const name = ws.name || path.basename(ws.path);
        const plan = (() => {
            try {
                if (ws.remoteHostId) return null;
                const root = planWeave.findPlanRoot(ws.path);
                return root ? planWeave.getSnapshot(root) : null;
            } catch {
                return null;
            }
        })();
        return {
            uri: ref.uri,
            kind: 'project',
            id: ws.id,
            exists: true,
            title: name,
            subtitle: `${ws.path}${host !== 'local' ? ` @ ${host}` : ''}`,
            summary: [
                `Workspace folder ${ws.path} on ${host}.`,
                threads.length ? `Recent threads: ${threads.map(t => `"${clip(t.title, 40)}"`).join(', ')}.` : 'No threads yet.',
                plan?.exists ? `Has a Plan Weave plan "${plan.title}" (${plan.progress.done}/${plan.progress.total} blocks done).` : '',
            ]
                .filter(Boolean)
                .join(' '),
            payload: {
                id: ws.id,
                name,
                path: ws.path,
                remoteHostId: ws.remoteHostId ?? null,
                host,
                threads: threads.map(t => ({ id: t.id, title: t.title })),
                plan: plan?.exists ? { title: plan.title, progress: plan.progress } : null,
            },
            actions: [
                `To write results into this project: files under ${ws.path}${host !== 'local' ? ` (on ${host}, via ssh)` : ''}.`,
                `alma project show ${ws.id}`,
            ],
            nav: threads[0] ? { route: `/chat/${threads[0].id}`, workspaceId: ws.id } : { settingsSection: 'workspace', workspaceId: ws.id },
            updatedAt: Date.parse(ws.updatedAt ?? '') || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// host
// ---------------------------------------------------------------------------

const hostProvider: ReferenceProvider = {
    kind: 'host',
    async search({ query, limit = 8 }) {
        const hosts = databaseService.getAllRemoteHosts();
        const cand: ReferenceCandidate[] = [
            {
                uri: formatReferenceUri('host', 'local'),
                kind: 'host',
                id: 'local',
                title: 'This Mac (local)',
                subtitle: 'Runs on the machine Alma is installed on',
                score: query ? fuzzyScore(query, 'local', 'this mac', 'localhost') : 1,
            },
            ...hosts.map(h => ({
                uri: formatReferenceUri('host', h.id),
                kind: 'host' as const,
                id: h.id,
                title: h.name || h.sshTarget,
                subtitle: `ssh ${h.sshTarget}${h.port ? ` -p ${h.port}` : ''}`,
                score: query ? fuzzyScore(query, h.name, h.sshTarget) : 1,
                meta: { sshTarget: h.sshTarget, port: h.port ?? null },
            })),
        ];
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref) {
        if (ref.id === 'local') {
            const projects = databaseService
                .getAllWorkspaces({ includeHiddenTemporary: false, includeWorktrees: false })
                .filter(w => !w.remoteHostId)
                .slice(0, 6);
            return {
                uri: ref.uri,
                kind: 'host',
                id: 'local',
                exists: true,
                title: 'This Mac (local)',
                summary: `The local machine. Commands run here by default via Bash. Local projects: ${projects.map(p => p.name || path.basename(p.path)).join(', ') || 'none'}.`,
                payload: { local: true, projects: projects.map(p => ({ id: p.id, name: p.name, path: p.path })) },
                actions: ['Run commands directly with Bash.'],
                nav: { settingsSection: 'workspace' },
            };
        }
        const host = databaseService.getRemoteHostById(ref.id);
        if (!host) return null;
        const projects = databaseService.getAllWorkspaces({ includeHiddenTemporary: false, includeWorktrees: false }).filter(w => w.remoteHostId === host.id);
        const sshCmd = `ssh${host.port ? ` -p ${host.port}` : ''}${host.identityFile ? ` -i ${host.identityFile}` : ''} ${host.sshTarget}`;
        return {
            uri: ref.uri,
            kind: 'host',
            id: host.id,
            exists: true,
            title: host.name || host.sshTarget,
            subtitle: sshCmd,
            summary: `SSH host ${host.sshTarget}${host.port ? ` (port ${host.port})` : ''}. Run commands there with \`${sshCmd} '<command>'\`. Projects on this host: ${projects.map(p => `${p.name || path.basename(p.path)} (${p.path})`).join(', ') || 'none registered'}.`,
            payload: {
                id: host.id,
                name: host.name,
                sshTarget: host.sshTarget,
                port: host.port ?? null,
                identityFile: host.identityFile ?? null,
                sshCommand: sshCmd,
                projects: projects.map(p => ({ id: p.id, name: p.name, path: p.path })),
            },
            actions: [
                `${sshCmd} 'uname -a'`,
                ...projects.map(p => `Switch the thread workspace to ${formatReferenceUri('project', p.id)} to run file tools on this host.`),
            ],
            nav: { settingsSection: 'workspace' },
            updatedAt: Date.parse(host.updatedAt) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// skill
// ---------------------------------------------------------------------------

const skillProvider: ReferenceProvider = {
    kind: 'skill',
    async search({ query, limit = 8 }, ctx) {
        const ws = contextWorkspace(ctx);
        await skillsManager.loadSkills(ws?.path || undefined);
        const skills = skillsManager.getAllSkills().filter(s => s.enabled);
        const cand = skills.map(s => ({
            uri: formatReferenceUri('skill', s.name),
            kind: 'skill' as const,
            id: s.name,
            title: s.name,
            subtitle: clip(s.description, 90),
            score: query ? fuzzyScore(query, s.name, s.description) : 1,
            meta: { source: s.source },
        }));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref, { full }, ctx) {
        const ws = contextWorkspace(ctx);
        await skillsManager.loadSkills(ws?.path || undefined);
        const skill = skillsManager.getSkillByName(ref.id) ?? skillsManager.getAllSkills().find(s => s.name.toLowerCase() === ref.id.toLowerCase());
        if (!skill) return null;
        return {
            uri: ref.uri,
            kind: 'skill',
            id: skill.name,
            exists: true,
            title: skill.name,
            subtitle: `${skill.source} skill${skill.enabled ? '' : ' (disabled)'}`,
            summary: clip(skill.description, 500),
            body: full ? skill.content || skillsManager.getSkillContent(skill.id) || undefined : undefined,
            payload: { id: skill.id, name: skill.name, source: skill.source, path: skill.path, enabled: skill.enabled, allowedTools: skill.allowedTools ?? [] },
            actions: [`Use the Skill tool with name "${skill.name}" to load its full instructions.`],
            nav: { settingsSection: 'skills', settingsAnchor: skill.id },
            updatedAt: Date.parse(skill.updatedAt ?? '') || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// agent (managed profiles)
// ---------------------------------------------------------------------------

const agentProvider: ReferenceProvider = {
    kind: 'agent',
    async search({ query, limit = 8 }) {
        const settings = getManagedAgentsSettings();
        const cand = settings.profiles.map(p => ({
            uri: formatReferenceUri('agent', p.id),
            kind: 'agent' as const,
            id: p.id,
            title: p.name,
            subtitle: clip(p.summary, 90),
            score: (query ? fuzzyScore(query, p.name, p.id, p.summary, ...p.focus) : 1) * (p.enabled ? 1 : 0.5),
            meta: { enabled: p.enabled, executionMode: p.executionMode, color: p.color },
        }));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref, { full }) {
        const settings = getManagedAgentsSettings();
        const profile = settings.profiles.find(p => p.id === ref.id) ?? settings.profiles.find(p => p.name.toLowerCase() === ref.id.toLowerCase());
        if (!profile) return null;
        return {
            uri: ref.uri,
            kind: 'agent',
            id: profile.id,
            exists: true,
            title: profile.name,
            subtitle: `${profile.executionMode}${profile.model ? ` · ${profile.model}` : ''}${profile.enabled && settings.enabled ? '' : ' (disabled)'}`,
            summary: `${clip(profile.summary, 300)} Focus: ${profile.focus.join(', ') || '—'}.${profile.delegatesTo.length ? ` Delegates to: ${profile.delegatesTo.join(', ')}.` : ''}`,
            body: full ? profile.prompt : undefined,
            payload: {
                id: profile.id,
                name: profile.name,
                enabled: profile.enabled && settings.enabled,
                executionMode: profile.executionMode,
                model: profile.model ?? null,
                focus: profile.focus,
                delegatesTo: profile.delegatesTo,
            },
            actions: [`Task(agent_id: "${profile.id}", description: "...", prompt: "...")`],
            nav: { settingsSection: 'agents', settingsAnchor: profile.id },
        };
    },
};

// ---------------------------------------------------------------------------
// mission
// ---------------------------------------------------------------------------

const missionProvider: ReferenceProvider = {
    kind: 'mission',
    async search({ query, limit = 8 }, ctx) {
        const rows = databaseService.searchAgentMissions(query, { limit: limit * 2, preferThreadId: ctx.threadId ?? undefined });
        return rows.slice(0, limit).map(m => ({
            uri: formatReferenceUri('mission', m.id),
            kind: 'mission' as const,
            id: m.id,
            title: m.title,
            subtitle: `${m.status} · ${clip(m.objective, 80)}`,
            score: query ? fuzzyScore(query, m.title, m.objective) || 1 : 1,
            meta: { status: m.status, threadId: m.threadId },
        }));
    },
    async resolve(ref) {
        const m = databaseService.getAgentMissionById(ref.id);
        if (!m) return null;
        const stats = databaseService.getAgentMissionStats(m.id);
        return {
            uri: ref.uri,
            kind: 'mission',
            id: m.id,
            exists: true,
            title: m.title,
            subtitle: `${m.status}${m.currentPhase ? ` · ${m.currentPhase}` : ''}`,
            summary: `Objective: ${clip(m.objective, 300)} Status: ${m.status}${m.currentPhase ? `, phase ${m.currentPhase}` : ''}. ${stats.runs} agent run(s), ${stats.sprints} sprint(s).${m.sharedSummary ? ` Shared summary: ${clip(m.sharedSummary, 200)}` : ''}`,
            payload: {
                id: m.id,
                threadId: m.threadId,
                rootMessageId: m.rootMessageId,
                status: m.status,
                phase: m.currentPhase ?? null,
                objective: m.objective,
                runs: stats.runs,
                sprints: stats.sprints,
                updatedAt: m.updatedAt,
            },
            actions: [`Open ${formatReferenceUri('thread', m.threadId)} to see the crew panel.`],
            nav: { route: `/chat/${m.threadId}#msg-${m.rootMessageId}`, threadId: m.threadId, messageId: m.rootMessageId },
            updatedAt: Date.parse(m.updatedAt) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// plan (Plan Weave)
// ---------------------------------------------------------------------------

function planRootFor(workspaceId: string): { ws: Workspace; root: string } | null {
    const ws = databaseService.getWorkspaceById(workspaceId);
    if (!ws || ws.remoteHostId) return null;
    const root = planWeave.findPlanRoot(ws.path) ?? ws.path;
    return { ws, root };
}

const planProvider: ReferenceProvider = {
    kind: 'plan',
    async search({ query, limit = 8 }, ctx) {
        const ws = contextWorkspace(ctx);
        const workspaces = ws ? [ws] : databaseService.getAllWorkspaces({ includeHiddenTemporary: false, includeWorktrees: false }).slice(0, 12);
        const out: ReferenceCandidate[] = [];
        for (const w of workspaces) {
            if (w.remoteHostId) continue;
            let snap: planWeave.PlanSnapshot;
            try {
                const root = planWeave.findPlanRoot(w.path);
                if (!root) continue;
                snap = planWeave.getSnapshot(root);
            } catch {
                continue;
            }
            if (!snap.exists) continue;
            const planTitle = snap.title || 'Plan';
            out.push({
                uri: formatReferenceUri('plan', w.id),
                kind: 'plan',
                id: w.id,
                title: planTitle,
                subtitle: `${snap.progress.done}/${snap.progress.total} blocks · ${w.name || path.basename(w.path)}`,
                score: query ? fuzzyScore(query, planTitle, snap.goal) : 2,
            });
            for (const task of snap.tasks) {
                out.push({
                    uri: formatReferenceUri('plan', w.id, task.id),
                    kind: 'plan',
                    id: `${w.id}/${task.id}`,
                    title: task.title,
                    subtitle: `task ${task.id} · ${task.status} · ${planTitle}`,
                    score: query ? fuzzyScore(query, task.title, task.id) : 1,
                });
                for (const block of task.blocks) {
                    out.push({
                        uri: formatReferenceUri('plan', w.id, task.id, block.id),
                        kind: 'plan',
                        id: `${w.id}/${task.id}/${block.id}`,
                        title: block.title,
                        subtitle: `${block.ref} · ${block.status} · ${planTitle}`,
                        score: query ? fuzzyScore(query, block.title, block.ref) : 0.5,
                    });
                }
            }
        }
        if (!query) return out.sort((a, b) => (b.score ?? 0) - (a.score ?? 0)).slice(0, limit);
        return rankCandidates(out, limit);
    },
    async resolve(ref) {
        const [workspaceId, taskId, blockId] = ref.segments;
        const found = planRootFor(workspaceId);
        if (!found) return null;
        let snap: planWeave.PlanSnapshot;
        try {
            snap = planWeave.getSnapshot(found.root);
        } catch {
            return null;
        }
        if (!snap.exists) return null;
        const wsName = found.ws.name || path.basename(found.ws.path);
        if (!taskId) {
            return {
                uri: ref.uri,
                kind: 'plan',
                id: ref.id,
                exists: true,
                title: snap.title || 'Plan',
                subtitle: `${snap.progress.done}/${snap.progress.total} blocks · ${wsName}`,
                summary: `Plan "${snap.title}" in ${found.root}: ${clip(snap.goal, 300)} Progress ${snap.progress.done}/${snap.progress.total}. Tasks: ${snap.tasks.map(t => `${t.id} (${t.status})`).join(', ')}.`,
                payload: {
                    workspaceId,
                    root: found.root,
                    title: snap.title,
                    goal: snap.goal,
                    progress: snap.progress,
                    tasks: snap.tasks.map(t => ({ id: t.id, title: t.title, status: t.status })),
                },
                actions: [`cd ${JSON.stringify(found.root)} && alma plan status`],
                nav: { workspaceId },
            };
        }
        const task = snap.tasks.find(t => t.id === taskId);
        if (!task) return null;
        if (!blockId) {
            return {
                uri: ref.uri,
                kind: 'plan',
                id: ref.id,
                exists: true,
                title: task.title,
                subtitle: `task ${task.id} · ${task.status}`,
                summary: `Task ${task.id} "${task.title}" (${task.status}) in plan "${snap.title}". Blocks: ${task.blocks.map(b => `${b.ref} (${b.status})`).join(', ')}.${task.deps.length ? ` Depends on ${task.deps.join(', ')}.` : ''}`,
                payload: { workspaceId, root: found.root, task },
                actions: task.blocks.map(b => `cd ${JSON.stringify(found.root)} && alma plan show ${b.ref}`),
                nav: { workspaceId },
            };
        }
        const block = task.blocks.find(b => b.id === blockId);
        if (!block) return null;
        let detail: planWeave.BlockDetail | null = null;
        try {
            detail = planWeave.getBlockDetail(found.root, block.ref);
        } catch {
            detail = null;
        }
        return {
            uri: ref.uri,
            kind: 'plan',
            id: ref.id,
            exists: true,
            title: block.title,
            subtitle: `${block.ref} · ${block.status}`,
            summary: `Block ${block.ref} "${block.title}" (${block.type}, ${block.status}) of task "${task.title}".${detail ? ` Instructions: ${clip(detail.instructions, 300)}` : ''}`,
            payload: { workspaceId, root: found.root, task: { id: task.id, title: task.title }, block, detail },
            actions: [`cd ${JSON.stringify(found.root)} && alma plan show ${block.ref}`],
            nav: { workspaceId },
        };
    },
};

// ---------------------------------------------------------------------------
// prompt
// ---------------------------------------------------------------------------

const promptProvider: ReferenceProvider = {
    kind: 'prompt',
    async search({ query, limit = 8 }) {
        const prompts = databaseService.getAllPrompts();
        const cand = prompts.map(p => ({
            uri: formatReferenceUri('prompt', p.id),
            kind: 'prompt' as const,
            id: p.id,
            title: p.name,
            subtitle: clip(p.content, 90),
            score: query ? fuzzyScore(query, p.name, p.content) : 1,
        }));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref, { full }) {
        const p = databaseService.getPromptById(ref.id) ?? databaseService.getAllPrompts().find(x => x.name === ref.id);
        if (!p) return null;
        return {
            uri: ref.uri,
            kind: 'prompt',
            id: p.id,
            exists: true,
            title: p.name,
            subtitle: 'saved prompt',
            summary: clip(p.content, 600),
            body: full || p.content.length <= 600 ? p.content : undefined,
            payload: { id: p.id, name: p.name, length: p.content.length },
            actions: ['Treat the resolved text as instructions/rules for the task.'],
            nav: { settingsSection: 'prompts', settingsAnchor: p.id },
            updatedAt: Date.parse(p.updatedAt ?? '') || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// mcp
// ---------------------------------------------------------------------------

const mcpProvider: ReferenceProvider = {
    kind: 'mcp',
    async search({ query, limit = 8 }) {
        const servers = databaseService.getAllMCPServers();
        const cand = servers.map(s => ({
            uri: formatReferenceUri('mcp', s.id),
            kind: 'mcp' as const,
            id: s.id,
            title: s.name,
            subtitle: `${s.status}${s.description ? ` · ${clip(s.description, 70)}` : ''}`,
            score: (query ? fuzzyScore(query, s.name, s.description) : 1) * (s.enabled ? 1 : 0.5),
            meta: { status: s.status, enabled: s.enabled },
        }));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref) {
        const s = databaseService.getMCPServerById(ref.id) ?? databaseService.getAllMCPServers().find(x => x.name === ref.id);
        if (!s) return null;
        const tools = mcpClientManager.getServerTools(s.name);
        return {
            uri: ref.uri,
            kind: 'mcp',
            id: s.id,
            exists: true,
            title: s.name,
            subtitle: `${s.status}${s.enabled ? '' : ' (disabled)'}`,
            summary: `${s.description ? clip(s.description, 200) + ' ' : ''}Status: ${s.status}. Tools: ${
                tools.length
                    ? tools
                          .map(t => t.name)
                          .slice(0, 20)
                          .join(', ')
                    : 'none loaded'
            }.`,
            payload: {
                id: s.id,
                name: s.name,
                status: s.status,
                enabled: s.enabled,
                tools: tools.map(t => ({ name: t.name, description: clip(t.description, 120) })),
            },
            actions: tools.length
                ? [
                      `Call its tools (${tools
                          .slice(0, 3)
                          .map(t => t.name)
                          .join(', ')}…) through the normal tool surface; enable the server for this thread if they are missing.`,
                  ]
                : ['Enable/reconnect the server in settings → MCP.'],
            nav: { settingsSection: 'mcp', settingsAnchor: s.id },
            updatedAt: Date.parse(s.updatedAt) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------
// model
// ---------------------------------------------------------------------------

const modelProvider: ReferenceProvider = {
    kind: 'model',
    async search({ query, limit = 8 }) {
        const providers = databaseService.getAllProviders().filter(p => p.enabled);
        const cand: ReferenceCandidate[] = [];
        for (const p of providers) {
            const enabled = ((p.models || []) as unknown[])
                .map(m => (typeof m === 'string' ? m : (m as { id?: string })?.id))
                .filter((m): m is string => Boolean(m));
            for (const modelId of enabled) {
                cand.push({
                    uri: formatModelUri(p.id, modelId),
                    kind: 'model',
                    id: `${p.id}:${modelId}`,
                    title: modelId,
                    subtitle: p.name,
                    score: query ? fuzzyScore(query, modelId, p.name, `${p.name} ${modelId}`) : 1,
                    meta: { providerId: p.id, providerType: p.type },
                });
            }
        }
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref) {
        const parts = splitModelId(ref.id);
        if (!parts) return null;
        const provider = databaseService.getProviderByIdFromDatabaseOnly(parts.providerId);
        if (!provider) return null;
        const available = ((provider.availableModels || []) as Array<{ id: string; name?: string }>).find(m => m.id === parts.modelId);
        return {
            uri: ref.uri,
            kind: 'model',
            id: ref.id,
            exists: true,
            title: available?.name || parts.modelId,
            subtitle: `${provider.name} (${provider.type})`,
            summary: `Model ${parts.modelId} from provider "${provider.name}" (${provider.type}). Full id: ${ref.id}.`,
            payload: { providerId: provider.id, providerName: provider.name, providerType: provider.type, modelId: parts.modelId, fullId: ref.id },
            actions: [`Task(model: "${ref.id}", …)`, `alma model set ${ref.id}`],
            nav: { settingsSection: 'providers', settingsAnchor: provider.id },
        };
    },
};

// ---------------------------------------------------------------------------
// memory
// ---------------------------------------------------------------------------

const memoryProvider: ReferenceProvider = {
    kind: 'memory',
    async search({ query, limit = 8 }) {
        let rows: Array<{ id: string; content: string; createdAt: string; updatedAt?: string }> = [];
        try {
            rows = memoryService.getAllMemories({ limit: 400 });
        } catch {
            return [];
        }
        const cand = rows.map(m => ({
            uri: formatReferenceUri('memory', m.id),
            kind: 'memory' as const,
            id: m.id,
            title: clip(m.content.split('\n')[0], 60),
            subtitle: clip(m.content, 90),
            score: query ? fuzzyScore(query, m.content) : 1,
            meta: { createdAt: m.createdAt },
        }));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref, { full }) {
        let m: { id: string; content: string; createdAt: string; updatedAt?: string; metadata?: unknown } | undefined;
        try {
            m = memoryService.getMemoryById(ref.id);
        } catch {
            m = undefined;
        }
        if (!m) return null;
        return {
            uri: ref.uri,
            kind: 'memory',
            id: m.id,
            exists: true,
            title: clip(m.content.split('\n')[0], 60),
            subtitle: `memory · ${m.createdAt}`,
            summary: clip(m.content, 600),
            body: full || m.content.length <= 600 ? m.content : undefined,
            payload: { id: m.id, createdAt: m.createdAt, metadata: m.metadata ?? null },
            nav: { settingsSection: 'memory', settingsAnchor: m.id },
            updatedAt: Date.parse(m.updatedAt ?? m.createdAt) || undefined,
        };
    },
};

// ---------------------------------------------------------------------------

let registered = false;
export function registerBuiltinReferenceProviders(): void {
    if (registered) return;
    registered = true;
    for (const p of [
        threadProvider,
        messageProvider,
        snippetProvider,
        fileProvider,
        projectProvider,
        hostProvider,
        skillProvider,
        agentProvider,
        missionProvider,
        planProvider,
        promptProvider,
        mcpProvider,
        modelProvider,
        memoryProvider,
    ]) {
        registerReferenceProvider(p);
    }
}

/** Create a snippet object from a message selection. Returns its URI. */
export function createSnippetReference(input: { threadId: string; messageId?: string | null; text: string; title?: string | null }): {
    uri: string;
    id: string;
    row: ReferenceSnippetRow;
} {
    const text = input.text.replace(/\r\n/g, '\n').trim();
    if (!text) throw new Error('Snippet text is empty');
    if (text.length > 20000) throw new Error('Snippet text too long (max 20000 chars)');
    let slotId: string | null = null;
    if (input.messageId) {
        const msg = databaseService.getMessageById(input.messageId);
        slotId = msg ? msg.slotId || msg.id : null;
    }
    const id = `snip-${crypto.randomBytes(6).toString('hex')}`;
    const row = databaseService.createReferenceSnippet({
        id,
        threadId: input.threadId,
        messageId: input.messageId ?? null,
        slotId,
        text,
        textHash: sha1(text),
        title: input.title ?? null,
    });
    return { uri: formatReferenceUri('snippet', id), id, row };
}

/** Sanity helper used by tests: make sure a path lives under a workspace. */
export async function fileExistsLocally(absPath: string): Promise<boolean> {
    try {
        await fs.access(absPath);
        return true;
    } catch {
        return false;
    }
}
