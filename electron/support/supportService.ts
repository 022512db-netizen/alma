/**
 * 零权限官方客服 (Zero-permission official support).
 *
 * Threat model: assume the support side may be COMPROMISED. Containment is
 * structural, not prompt-level:
 * - The support session runs through its OWN generation path with a literally
 *   EMPTY toolset — no Bash/Read/MCP/skills, no reference or memory
 *   injection. There is no code path by which the session can gain a
 *   capability, no matter what anyone types.
 * - Sessions are ephemeral: in-memory only, destroyed on close or after
 *   30min idle. They never touch threads, project memory or long-term memory.
 * - Sessions start ONLY on explicit user action; nothing wakes one up.
 * - A local DEFENSE layer, whose rules live in this file and cannot be
 *   altered by conversation content, screens both directions:
 *     inbound  — flags/terminates on credential requests, command/download
 *                induction, security-off induction, permission requests;
 *     outbound — blocks the user's own configured provider API keys and
 *                warns on secret-shaped strings before anything is sent.
 * - Evidence flows one way only, by hand: fixed exporters produce previews
 *   the user prunes and confirms. Nothing is attached silently.
 */
import { app } from '../headless/electron-shim';
import supportPack from './pack.md?raw';
import { streamText, type LanguageModel, type ModelMessage } from 'ai';
import { databaseService } from '../database-sqlite';
import { rearview } from '../rearview';
import { screenInbound, screenOutboundShapes, type DefenseFlag } from './defense';
import { triageReply } from './triage';

export { screenInbound, type DefenseFlag } from './defense';

// Bundled knowledge pack (?raw → compiled into the code-signed bundle, so
// updating the pack rides the normal release train). A remotely-fetched pack
// MUST NOT be added without ed25519 signature verification
// (see docs/support-bot-design.md).
function loadPack(): string {
    return supportPack;
}

/**
 * 出站：形状检查（defense.ts）+ 与本地已配置 Provider Key 的精确比对。
 */
export function screenOutbound(text: string): DefenseFlag[] {
    const flags: DefenseFlag[] = [...screenOutboundShapes(text)];
    try {
        const providers = databaseService.getAllProviders?.() ?? [];
        for (const p of providers) {
            const key = (p as { apiKey?: string | null }).apiKey;
            if (key && key.length >= 8 && text.includes(key)) {
                flags.push({
                    severity: 'terminate',
                    rule: 'own_api_key',
                    reason: `内容中包含你配置的 Provider「${(p as { name?: string }).name ?? ''}」的 API Key — 已阻止发送，请删除后重试`,
                });
            }
        }
    } catch {
        /* provider table unavailable — shape checks already applied */
    }
    return flags;
}

// ---------------------------------------------------------------------------
// Fixed exporters — each returns TEXT for the user to preview, prune, confirm.
// ---------------------------------------------------------------------------

export type SupportExportKind = 'version' | 'errors' | 'tasks' | 'rearview';

export async function buildExport(kind: SupportExportKind): Promise<{ title: string; text: string }> {
    switch (kind) {
        case 'version': {
            return {
                title: '版本信息',
                text: [
                    `Alma ${app.getVersion()}`,
                    `platform: ${process.platform} ${process.arch}`,
                    `electron: ${process.versions.electron ?? 'headless'}  node: ${process.versions.node}`,
                ].join('\n'),
            };
        }
        case 'errors': {
            const abnormal = rearview
                .readEntries(500)
                .filter(e => e.m !== '✓')
                .slice(0, 20);
            return {
                title: '错误摘要（异常足迹）',
                text: abnormal.length ? abnormal.map(e => `${e.t} ${e.c} ${e.m}`).join('\n') : '（最近 500 条足迹中没有异常 — 问题可能不在已覆盖的系统边界上）',
            };
        }
        case 'tasks': {
            const { listTasks } = await import('../tools/taskManager');
            const recent = listTasks()
                .sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || ''))
                .slice(0, 10);
            return {
                title: '最近 Task 状态',
                text: recent.length
                    ? recent.map(t => `${t.updatedAt?.slice(0, 16) ?? '?'} [${t.status}] ${t.subagentType} — ${t.description}`).join('\n')
                    : '（没有最近的 Task）',
            };
        }
        case 'rearview': {
            await rearview.syncFromGo();
            const entries = rearview.readEntries(30);
            return {
                title: '倒后镜片段（最近 30 条）',
                text: entries.length ? entries.map(e => `${e.t} ${e.c} ${e.m}`).join('\n') : '（倒后镜为空）',
            };
        }
    }
}

// ---------------------------------------------------------------------------
// Sessions — in-memory only, ephemeral by construction.
// ---------------------------------------------------------------------------

interface SupportSession {
    id: string;
    messages: ModelMessage[];
    createdAt: number;
    lastActivityAt: number;
    terminated: string | null; // defense reason, once tripped
}

const SESSION_IDLE_MS = 30 * 60_000;
const MAX_TURNS = 60;

class SupportService {
    private sessions = new Map<string, SupportSession>();
    private sweeper: ReturnType<typeof setInterval> | null = null;

    private ensureSweeper(): void {
        if (this.sweeper) return;
        this.sweeper = setInterval(() => {
            const now = Date.now();
            for (const [id, s] of this.sessions) {
                if (now - s.lastActivityAt > SESSION_IDLE_MS) this.destroy(id);
            }
        }, 5 * 60_000);
        this.sweeper.unref?.();
    }

    create(): { id: string } {
        this.ensureSweeper();
        const id = `sup_${Math.random().toString(36).slice(2, 12)}`;
        this.sessions.set(id, { id, messages: [], createdAt: Date.now(), lastActivityAt: Date.now(), terminated: null });
        rearview.begin(`support:${id}`, 'support');
        return { id };
    }

    get(id: string): SupportSession | undefined {
        return this.sessions.get(id);
    }

    destroy(id: string): void {
        const s = this.sessions.get(id);
        if (!s) return;
        this.sessions.delete(id);
        rearview.end(`support:${id}`, s.terminated ? '!' : '✓');
    }

    terminate(id: string, reason: string): void {
        const s = this.sessions.get(id);
        if (s) s.terminated = reason;
    }

    /**
     * One support turn. The ONLY generation call in this file — note what it
     * does NOT have: tools, references, memory, skills, thread persistence.
     *
     * `model` may be null — the support bot's audience is exactly the users
     * whose model setup is broken, so it must never depend on one. With no
     * model (or when the model dies before producing a single character) the
     * turn falls back to the deterministic offline triage engine and says so
     * via a `mode` event.
     */
    async *chat(
        id: string,
        userText: string,
        model: LanguageModel | null
    ): AsyncGenerator<
        | { type: 'delta'; text: string }
        | { type: 'flags'; flags: DefenseFlag[] }
        | { type: 'mode'; mode: 'offline'; reason: 'no_model' | 'model_failed' }
        | { type: 'error'; message: string }
        | { type: 'done'; terminated: string | null }
    > {
        const session = this.sessions.get(id);
        if (!session) throw new Error('support session not found (it may have expired — sessions are ephemeral)');
        if (session.terminated) throw new Error(`session terminated by defense layer: ${session.terminated}`);
        if (session.messages.length / 2 >= MAX_TURNS) throw new Error('session turn limit reached — please start a new session');
        session.lastActivityAt = Date.now();
        session.messages.push({ role: 'user', content: userText });
        rearview.visit(`support:${id}`, 'provider');

        let full = '';
        let modeAnnounced = false;
        if (model) {
            try {
                const result = streamText({
                    model,
                    system: loadPack(),
                    messages: session.messages,
                    // ZERO tools. This absence is the security boundary.
                    abortSignal: AbortSignal.timeout(120_000),
                });
                for await (const delta of result.textStream) {
                    full += delta;
                    yield { type: 'delta', text: delta };
                }
            } catch (err) {
                if (full) {
                    // Partial answer then the model died: keep the partial as
                    // the turn and surface the error honestly.
                    session.messages.push({ role: 'assistant', content: full });
                    const flags = screenInbound(full);
                    if (flags.length) yield { type: 'flags', flags };
                    const kill = flags.find(f => f.severity === 'terminate');
                    if (kill) this.terminate(id, kill.reason);
                    yield { type: 'error', message: err instanceof Error ? err.message : String(err) };
                    yield { type: 'done', terminated: session.terminated };
                    return;
                }
                yield { type: 'mode', mode: 'offline', reason: 'model_failed' };
                modeAnnounced = true;
            }
        } else {
            yield { type: 'mode', mode: 'offline', reason: 'no_model' };
            modeAnnounced = true;
        }

        if (!full) {
            // Covers the third silence: the SDK can swallow connection errors
            // and end the textStream EMPTY without throwing. A model that never
            // spoke is a failed model — announce, then triage.
            if (!modeAnnounced) yield { type: 'mode', mode: 'offline', reason: 'model_failed' };
            full = triageReply(userText).reply;
            yield { type: 'delta', text: full };
        }
        session.messages.push({ role: 'assistant', content: full });

        const flags = screenInbound(full);
        if (flags.length) yield { type: 'flags', flags };
        const kill = flags.find(f => f.severity === 'terminate');
        if (kill) this.terminate(id, kill.reason);
        yield { type: 'done', terminated: session.terminated };
    }
}

export const supportService = new SupportService();
