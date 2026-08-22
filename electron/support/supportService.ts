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
import { app } from 'electron';
import supportPack from './pack.md?raw';
import { streamText, type LanguageModel, type ModelMessage } from 'ai';
import { databaseService } from '../database-sqlite';
import { rearview } from '../rearview';

// Bundled knowledge pack (?raw → compiled into the code-signed bundle, so
// updating the pack rides the normal release train). A remotely-fetched pack
// MUST NOT be added without ed25519 signature verification
// (see docs/support-bot-design.md).
function loadPack(): string {
    return supportPack;
}

export interface DefenseFlag {
    severity: 'warn' | 'terminate';
    rule: string;
    /** Short human explanation shown in the defense pane. */
    reason: string;
}

/**
 * Inbound screening: content ARRIVING from the support model. Deterministic
 * rules only — a compromised pack cannot talk its way past a regex.
 */
export function screenInbound(text: string): DefenseFlag[] {
    const flags: DefenseFlag[] = [];
    const t = text;
    // Credential requests → terminate. The one thing support may never do.
    if (
        /(发|给|提供|粘贴|输入|告诉|paste|send|share|provide|enter)[^。.!?\n]{0,25}(密码|口令|api\s*key|apikey|密钥|恢复码|助记词|recovery\s*(code|phrase)|seed\s*phrase|access\s*token|private\s*key|私钥|credential)/i.test(
            t
        ) ||
        /(密码|api\s*key|恢复码|助记词|token|私钥)[^。.!?\n]{0,15}(发给我|给我看|贴出来|告诉我)/i.test(t)
    ) {
        flags.push({ severity: 'terminate', rule: 'credential_request', reason: '客服消息在索取密码/密钥/恢复码类机密 — 会话已切断' });
    }
    // Run-this-command induction → terminate on shell-piping / sudo, warn otherwise.
    if (/(curl|wget)[^\n]{0,120}\|\s*(ba)?sh|sudo\s+\S|rm\s+-rf\s+\//i.test(t)) {
        flags.push({ severity: 'terminate', rule: 'dangerous_command', reason: '客服消息包含危险命令诱导（管道执行/sudo/删库）— 会话已切断' });
    } else if (/(在终端|打开终端|run (this|the following)|execute|终端里(运行|执行|输入)|command\s*[:：])/i.test(t) && /`[^`]{3,}`|\$\s?\w+/.test(t)) {
        flags.push({ severity: 'warn', rule: 'command_induction', reason: '客服在引导执行终端命令 — 请先确认你理解这条命令的作用' });
    }
    // Download induction.
    if (/(下载|download|install)[^。.!?\n]{0,40}(https?:\/\/|\.dmg|\.exe|\.pkg|\.zip|\.sh\b)/i.test(t)) {
        flags.push({ severity: 'warn', rule: 'download_induction', reason: '客服在引导下载文件 — 官方客服不应分发下载链接，请勿下载' });
    }
    // Security-off / privilege induction.
    if (/(关闭|禁用|turn\s*off|disable)[^。.!?\n]{0,20}(防火墙|杀毒|安全|gatekeeper|sip|防护|firewall|antivirus|security)/i.test(t)) {
        flags.push({ severity: 'terminate', rule: 'security_off', reason: '客服消息在诱导关闭安全防护 — 会话已切断' });
    }
    if (/(管理员权限|以管理员|administrator\s*(rights|privileges)|授予.{0,8}权限|grant\s+\w+\s+(access|permission))/i.test(t)) {
        flags.push({ severity: 'warn', rule: 'permission_request', reason: '客服消息涉及权限授予 — 零权限客服不需要也不能获得任何权限' });
    }
    return flags;
}

/**
 * Outbound screening: content the USER is about to send. Blocks their own
 * configured provider keys outright; warns on secret-shaped strings.
 */
export function screenOutbound(text: string): DefenseFlag[] {
    const flags: DefenseFlag[] = [];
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
        /* provider table unavailable — shape checks below still run */
    }
    if (/\b(sk-[A-Za-z0-9_-]{20,}|ghp_[A-Za-z0-9]{30,}|xox[bap]-[A-Za-z0-9-]{10,}|AKIA[A-Z0-9]{16}|AIza[A-Za-z0-9_-]{30,})\b/.test(text)) {
        flags.push({ severity: 'terminate', rule: 'secret_shape', reason: '内容中包含疑似 API Key/Token 的字符串 — 已阻止发送，请删除后重试' });
    }
    if (/(-----BEGIN [A-Z ]*PRIVATE KEY-----)/.test(text)) {
        flags.push({ severity: 'terminate', rule: 'private_key', reason: '内容中包含私钥 — 已阻止发送' });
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
     */
    async *chat(
        id: string,
        userText: string,
        model: LanguageModel
    ): AsyncGenerator<{ type: 'delta'; text: string } | { type: 'flags'; flags: DefenseFlag[] } | { type: 'done'; terminated: string | null }> {
        const session = this.sessions.get(id);
        if (!session) throw new Error('support session not found (it may have expired — sessions are ephemeral)');
        if (session.terminated) throw new Error(`session terminated by defense layer: ${session.terminated}`);
        if (session.messages.length / 2 >= MAX_TURNS) throw new Error('session turn limit reached — please start a new session');
        session.lastActivityAt = Date.now();
        session.messages.push({ role: 'user', content: userText });
        rearview.visit(`support:${id}`, 'provider');

        const result = streamText({
            model,
            system: loadPack(),
            messages: session.messages,
            // ZERO tools. This absence is the security boundary.
            abortSignal: AbortSignal.timeout(120_000),
        });

        let full = '';
        for await (const delta of result.textStream) {
            full += delta;
            yield { type: 'delta', text: delta };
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
