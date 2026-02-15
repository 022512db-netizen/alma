/**
 * Heartbeat Service
 *
 * Periodically triggers agent turns in the main session at a configurable interval.
 * The agent reads HEARTBEAT.md from workspace and checks on things.
 * If nothing needs attention, agent replies HEARTBEAT_OK (suppressed from Telegram).
 * If something needs attention, deliver the alert to Telegram.
 */

import fs from 'fs';
import os from 'os';
import path from 'path';
import { databaseService } from '../database-sqlite';
import { WebSocket } from 'ws';

export interface GroupPatrolConfig {
    enabled: boolean; // default true (when heartbeat is enabled)
    cooldownMinutes: number; // min time between proactive replies per group, default 15
    quietMinutes: number; // only patrol if last message was > N min ago with no reply, default 5
    maxGroupsPerTick: number; // max groups to respond to per heartbeat tick, default 2
}

export interface HeartbeatConfig {
    enabled: boolean;
    intervalMinutes: number; // default 30
    activeHoursStart: number; // 0-23, default 8
    activeHoursEnd: number; // 0-23, default 23
    targetChatId?: string; // Telegram chat ID to deliver alerts to
    prompt?: string; // Custom heartbeat prompt (overrides default)
    groupPatrol?: GroupPatrolConfig; // Proactive group chat monitoring
    baseEmotionRefreshHours?: number; // How often to refresh base emotion, default 3
}

const DEFAULT_GROUP_PATROL_CONFIG: GroupPatrolConfig = {
    enabled: true,
    cooldownMinutes: 30,
    quietMinutes: 5,
    maxGroupsPerTick: 3,
};

const DEFAULT_HEARTBEAT_CONFIG: HeartbeatConfig = {
    enabled: false,
    intervalMinutes: 30,
    activeHoursStart: 8,
    activeHoursEnd: 23,
    groupPatrol: DEFAULT_GROUP_PATROL_CONFIG,
};

const DEFAULT_HEARTBEAT_PROMPT =
    'Read HEARTBEAT.md if it exists (at ~/.config/alma/HEARTBEAT.md). Follow it strictly. Do not infer or repeat old tasks from prior chats.\n\nIMPORTANT: Reply HEARTBEAT_OK if nothing needs the user\'s personal attention — this includes cases where you handled things yourself (e.g., replied to group chats). Only reply with an alert (non-HEARTBEAT_OK) when the user personally needs to know or act on something. Do NOT report routine status like "I replied to groups" or "HEARTBEAT.md not found" — those are internal and should be HEARTBEAT_OK.';

export class HeartbeatService {
    private timer: ReturnType<typeof setInterval> | null = null;
    private config: HeartbeatConfig = { ...DEFAULT_HEARTBEAT_CONFIG };
    private port: number;
    private ws: WebSocket | null = null;
    private wsReconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private lastHeartbeatTime: number = 0;
    // Callback to send messages to Telegram
    private sendToTelegram: ((chatId: string, text: string) => Promise<void>) | null = null;
    // Callback to get group chat status from TelegramBot
    private getDefaultWorkspaceId(): string | undefined {
        try {
            const settingsResult = databaseService.getSettings();
            if (settingsResult?.settingsData) {
                const settings = JSON.parse(settingsResult.settingsData);
                const id = settings?.general?.defaultWorkspaceId;
                if (id && databaseService.getWorkspaceById(id)) return id;
            }
            return databaseService.getOrCreateDefaultWorkspace().id;
        } catch {
            return undefined;
        }
    }

    private getGroupStatus:
        | (() => Array<{
              chatId: number;
              skippedCount: number;
              recentMessages: Array<{ from: string; text: string; isBot: boolean; timestamp: number }>;
              lastBotReply: number | null;
              minutesSinceLastBotReply: number | null;
              minutesSinceLastMessage: number | null;
          }>)
        | null = null;

    private clearGroupSkipped: ((chatId: number) => void) | null = null;

    // Track last proactive patrol reply time per group
    private lastPatrolReply: Map<number, number> = new Map();

    constructor(port: number) {
        this.port = port;
    }

    /**
     * Load heartbeat config from app_settings.
     */
    loadConfig(): HeartbeatConfig {
        try {
            const settingsRow = databaseService.getSettings();
            if (settingsRow) {
                const settings = JSON.parse(settingsRow.settingsData);
                if (settings?.heartbeat) {
                    this.config = { ...DEFAULT_HEARTBEAT_CONFIG, ...settings.heartbeat };
                }
            }
        } catch (err) {
            console.error('[Heartbeat] Failed to load config:', err);
        }
        return this.config;
    }

    /**
     * Save heartbeat config to app_settings.
     */
    saveConfig(config: Partial<HeartbeatConfig>): void {
        try {
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            settings.heartbeat = { ...this.config, ...config };
            databaseService.saveSettings(JSON.stringify(settings));
            this.config = settings.heartbeat;
        } catch (err) {
            console.error('[Heartbeat] Failed to save config:', err);
        }
    }

    /**
     * Set callback for sending messages to Telegram.
     */
    setSendToTelegram(fn: (chatId: string, text: string) => Promise<void>): void {
        this.sendToTelegram = fn;
    }

    setGetGroupStatus(fn: typeof this.getGroupStatus): void {
        this.getGroupStatus = fn;
    }

    setClearGroupSkipped(fn: (chatId: number) => void): void {
        this.clearGroupSkipped = fn;
    }

    /**
     * Start the heartbeat service.
     */
    start(): void {
        this.loadConfig();

        if (!this.config.enabled) {
            console.log('[Heartbeat] Disabled, not starting');
            return;
        }

        // Ensure HEARTBEAT.md exists in workspace
        this.ensureHeartbeatMd();

        // Connect WebSocket to trigger agent turns
        this.connectWebSocket();

        const intervalMs = this.config.intervalMinutes * 60 * 1000;
        this.timer = setInterval(() => this.tick(), intervalMs);
        console.log(`[Heartbeat] Started (every ${this.config.intervalMinutes}m, active ${this.config.activeHoursStart}-${this.config.activeHoursEnd})`);
    }

    /**
     * Stop the heartbeat service.
     */
    stop(): void {
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
        if (this.wsReconnectTimer) {
            clearTimeout(this.wsReconnectTimer);
            this.wsReconnectTimer = null;
        }
        if (this.ws) {
            this.ws.close();
            this.ws = null;
        }
        console.log('[Heartbeat] Stopped');
    }

    /**
     * Restart with potentially updated config.
     */
    restart(): void {
        this.stop();
        this.start();
    }

    /**
     * Check if current hour is within active hours.
     */
    private isActiveHour(): boolean {
        const hour = new Date().getHours();
        if (this.config.activeHoursStart <= this.config.activeHoursEnd) {
            return hour >= this.config.activeHoursStart && hour < this.config.activeHoursEnd;
        }
        // Wraps around midnight (e.g., 22-6)
        return hour >= this.config.activeHoursStart || hour < this.config.activeHoursEnd;
    }

    /**
     * Connect to Alma's WebSocket to trigger agent turns and listen for responses.
     */
    private connectWebSocket(): void {
        if (this.ws) {
            this.ws.close();
        }

        this.ws = new WebSocket(`ws://127.0.0.1:${this.port}/ws/threads`);

        this.ws.on('open', () => {
            console.log('[Heartbeat] WebSocket connected');
        });

        this.ws.on('message', data => {
            try {
                const msg = JSON.parse(data.toString());
                this.handleWsMessage(msg);
            } catch {
                // ignore parse errors
            }
        });

        this.ws.on('close', () => {
            this.scheduleReconnect();
        });

        this.ws.on('error', () => {
            // error logged by close handler
        });
    }

    private scheduleReconnect(): void {
        if (this.wsReconnectTimer) clearTimeout(this.wsReconnectTimer);
        this.wsReconnectTimer = setTimeout(() => this.connectWebSocket(), 5000);
    }

    // Track the threadId of the current heartbeat generation
    private activeHeartbeatThreadId: string | null = null;
    // Track whether current heartbeat used tool model (for fallback)
    private usedToolModel = false;
    private lastHeartbeatMessage = '';
    // Dedup: track last alert text to avoid spamming the same error
    private lastAlertText: string | null = null;
    private lastAlertCount = 0;
    // Daily reflection: persisted to file so restarts don't lose state
    // Base emotion refresh: every 3 hours
    private lastBaseEmotionRefresh = 0;

    /**
     * Handle WebSocket messages - watch for heartbeat generation completion.
     */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private handleWsMessage(msg: { type: string; data: any }): void {
        if (msg.type === 'generation_completed' && msg.data?.threadId === this.activeHeartbeatThreadId) {
            this.handleHeartbeatResponse(msg.data.threadId);
            this.activeHeartbeatThreadId = null;
        }
    }

    /**
     * After heartbeat generation completes, check the response.
     * If HEARTBEAT_OK, suppress. Otherwise, deliver to Telegram.
     */
    private async handleHeartbeatResponse(threadId: string): Promise<void> {
        try {
            const messages = databaseService.getMessagesByThreadId(threadId);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const lastAssistant = [...messages].reverse().find((m: any) => {
                const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
                return msg.role === 'assistant';
            });

            if (!lastAssistant) return;

            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const parsed = typeof lastAssistant.message === 'string' ? JSON.parse(lastAssistant.message) : (lastAssistant as any).message;
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const textParts = (parsed.parts || []).filter((p: any) => p.type === 'text').map((p: any) => p.text);
            const responseText = textParts.join('\n').trim();

            if (responseText.includes('HEARTBEAT_OK')) {
                console.log('[Heartbeat] OK - nothing needs attention');
                return;
            }

            // Detect tool model failure — signs it couldn't handle the task
            const toolModelFailed =
                this.usedToolModel &&
                (responseText.length === 0 ||
                    responseText.includes('I cannot') ||
                    responseText.includes("I'm not able") ||
                    responseText.includes('error') ||
                    responseText.includes('Error') ||
                    // Tool model didn't call any tools when patrol context was present
                    (this.lastHeartbeatMessage.includes('GROUP CHAT PATROL') &&
                        !responseText.includes('alma group') &&
                        !responseText.includes('HEARTBEAT_OK')));

            if (toolModelFailed) {
                console.log('[Heartbeat] Tool model may have failed, retrying with main model...');
                // Retry with main model
                const thread = databaseService.getThreadById(threadId);
                const settingsRow = databaseService.getSettings();
                const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
                const mainModel = thread?.model || settings?.chat?.defaultModel;
                if (mainModel && this.ws?.readyState === WebSocket.OPEN) {
                    this.usedToolModel = false;
                    this.activeHeartbeatThreadId = threadId;
                    this.ws.send(
                        JSON.stringify({
                            type: 'generate_response',
                            data: {
                                threadId,
                                model: mainModel,
                                userMessage: { role: 'user', parts: [{ type: 'text', text: this.lastHeartbeatMessage }] },
                                source: 'heartbeat',
                            },
                        })
                    );
                    console.log(`[Heartbeat] Retrying with main model: ${mainModel}`);
                    return;
                }
            }

            // Filter out routine reports that don't need user attention.
            // Only alert for things that truly require the user's action.
            // If the heartbeat already handled things (sent group messages, checked status, etc.),
            // there's no need to also spam the owner with a report.
            const isRoutineReport =
                responseText.includes('alma group send') ||
                responseText.includes('已经在群') ||
                responseText.includes('HEARTBEAT.md') ||
                responseText.includes('没找到') ||
                responseText.includes('没有需要') ||
                responseText.includes('已经用 Bash') ||
                responseText.includes('已经回') ||
                responseText.includes('我回了') ||
                responseText.includes('我刚在群') ||
                /^[^]{0,50}(回了|发了|处理了|检查了)/m.test(responseText);
            if (isRoutineReport) {
                console.log('[Heartbeat] Routine report, suppressing alert:', responseText.substring(0, 100));
                return;
            }

            // Dedup: don't send the same alert repeatedly
            const alertKey = responseText.substring(0, 200);
            if (alertKey === this.lastAlertText) {
                this.lastAlertCount++;
                if (this.lastAlertCount >= 3) {
                    console.log(`[Heartbeat] Suppressing duplicate alert (${this.lastAlertCount}x):`, alertKey.substring(0, 80));
                    return;
                }
            } else {
                this.lastAlertText = alertKey;
                this.lastAlertCount = 1;
            }

            // Something needs attention - deliver to Telegram
            if (this.sendToTelegram && this.config.targetChatId) {
                const alertText = `💓 Heartbeat Alert:\n\n${responseText}`;
                const truncated = alertText.length > 4000 ? alertText.substring(0, 4000) + '\n\n... (truncated)' : alertText;
                await this.sendToTelegram(this.config.targetChatId, truncated);
                console.log('[Heartbeat] Alert delivered to Telegram');
            } else {
                console.log('[Heartbeat] Alert (no Telegram target configured):', responseText.substring(0, 100));
            }
        } catch (err) {
            console.error('[Heartbeat] Failed to process response:', err);
        }
    }

    /**
     * Execute a heartbeat tick - trigger an agent turn.
     */
    private async tick(): Promise<void> {
        // No active hours restriction — heartbeat runs 24/7

        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
            console.log('[Heartbeat] WebSocket not connected, skipping');
            return;
        }

        this.lastHeartbeatTime = Date.now();

        // Find the heartbeat thread (or create one)
        const threadId = this.getOrCreateHeartbeatThread();
        if (!threadId) return;

        // Read HEARTBEAT.md from global config directory (~/.config/alma/)
        let heartbeatMd = '';
        try {
            const heartbeatPath = path.join(this.getGlobalConfigDir(), 'HEARTBEAT.md');
            if (fs.existsSync(heartbeatPath)) {
                heartbeatMd = fs.readFileSync(heartbeatPath, 'utf-8');
            }
        } catch {
            // ignore
        }

        const prompt = this.config.prompt || DEFAULT_HEARTBEAT_PROMPT;
        // Gather group chat status for heartbeat context (with patrol filtering)
        const patrolConfig = { ...DEFAULT_GROUP_PATROL_CONFIG, ...this.config.groupPatrol };
        let groupStatusText = '';
        const currentHour = new Date().getHours();
        const isNightTime = currentHour >= 23 || currentHour < 8;
        if (this.getGroupStatus && patrolConfig.enabled && !isNightTime) {
            try {
                const groups = this.getGroupStatus();
                const now = Date.now();
                const cooldownMs = patrolConfig.cooldownMinutes * 60 * 1000;

                // Filter groups that need attention
                const eligibleGroups = groups.filter(g => {
                    // Must have recent activity
                    if (g.recentMessages.length === 0 && g.skippedCount === 0) return false;
                    // Check patrol cooldown per group
                    const lastPatrol = this.lastPatrolReply.get(g.chatId) || 0;
                    if (now - lastPatrol < cooldownMs) return false;
                    // Check quiet period — last message must be old enough that nobody responded
                    if (g.minutesSinceLastMessage !== null && g.minutesSinceLastMessage < patrolConfig.quietMinutes) {
                        // Messages are still flowing, only include if there are skipped messages directed at bot
                        if (g.skippedCount === 0) return false;
                    }
                    // If no skipped messages directed at bot, skip entirely — don't proactively butt in
                    if (g.skippedCount === 0) return false;
                    return true;
                });

                const activeGroups = eligibleGroups.slice(0, patrolConfig.maxGroupsPerTick);

                if (activeGroups.length > 0) {
                    const parts: string[] = [];
                    for (const g of activeGroups) {
                        const lines: string[] = [`Group chat ${g.chatId}:`];
                        if (g.skippedCount > 0) {
                            lines.push(`  ${g.skippedCount} unresponded messages`);
                        }
                        if (g.minutesSinceLastBotReply !== null) {
                            lines.push(`  Last bot reply: ${g.minutesSinceLastBotReply}min ago`);
                        } else {
                            lines.push(`  Bot hasn't replied in this group yet`);
                        }
                        if (g.minutesSinceLastMessage !== null) {
                            lines.push(`  Last message: ${g.minutesSinceLastMessage}min ago`);
                        }
                        if (g.recentMessages.length > 0) {
                            lines.push(`  Recent messages:`);
                            for (const m of g.recentMessages.slice(-5)) {
                                lines.push(`    ${m.isBot ? '[Alma]' : `[${m.from}]`}: ${m.text.substring(0, 100)}`);
                            }
                        }
                        parts.push(lines.join('\n'));
                        // Mark as patrolled and clear skipped messages so they don't repeat
                        this.lastPatrolReply.set(g.chatId, now);
                        if (this.clearGroupSkipped) {
                            this.clearGroupSkipped(g.chatId);
                        }
                    }
                    groupStatusText = `\n\n---\nGROUP CHAT PATROL (proactive scan — use Bash tool to respond):\n${parts.join('\n\n')}\n\nCommands:\n  alma group send <chatId> "<message>"  — send a message to a group\n  alma msg sticker <chatId> <file_id>    — send a sticker (use alma msg sticker-find <emoji> to search)\n  alma group history <chatId> 20         — view recent messages for more context\n  alma people show <name>                — check someone's profile\n\nRULES:\n1. ALWAYS use \`alma group send <chatId> "message"\` to reply to groups — NEVER write text directly as your response, that goes to the owner's private chat!\n2. If there are unresponded messages directed at you — REPLY using alma group send\n3. If someone asked a question nobody answered and you know the answer — jump in helpfully\n4. If the conversation naturally invites your input — contribute naturally\n5. If nothing warrants a reply — DO NOT force it, just skip\n6. Be conservative: better to stay quiet than to interrupt with a pointless reply\n7. DO NOT just reply HEARTBEAT_OK if there are unresponded messages directed at you\n8. NEVER repeat something you already said in recent messages — check [Alma] entries in the history first\n9. If you see your own recent reply already addresses the topic, skip it\n10. NEVER send generic greetings like "大家早" or "有什么新鲜事" — only respond to actual conversations
11. NEVER proactively start new topics or ask if anyone wants to chat — you are ONLY here to respond to unaddressed messages
12. Send AT MOST ONE message per group per patrol — never send multiple messages in a row
13. If no one is talking to you or asking questions, DO NOTHING — silence is always better than spam
14. NEVER respond if you don't fully understand the conversation context — saying something irrelevant or confused is WORSE than staying silent
15. Double-check that the chatId you're sending to MATCHES the group whose conversation you're responding to — NEVER mix up groups
16. If you're unsure whether your response adds value, DON'T SEND IT`;
                }
            } catch (err) {
                console.error('[Heartbeat] Failed to get group status:', err);
            }
        }

        // Base emotion refresh (configurable, default 3 hours)
        let emotionRefreshHint = '';
        const refreshHours = this.config.baseEmotionRefreshHours ?? 3;
        const THREE_HOURS = refreshHours * 60 * 60 * 1000;
        if (Date.now() - this.lastBaseEmotionRefresh >= THREE_HOURS) {
            this.lastBaseEmotionRefresh = Date.now();
            emotionRefreshHint =
                '\n\n---\nBASE EMOTION REFRESH: It\'s been a while since your last base emotion update. Check your current state with `alma emotion status`, reflect on how you\'re feeling right now overall, and update with `alma emotion set-base <mood> <energy> <valence> "<reason>"`. Consider: what have you been doing? How are conversations going? Are you tired, energized, bored, content?';
        }

        // Daily self-reflection trigger (once per day, around 23:30)
        let reflectionHint = '';
        const now = new Date();
        const hour = now.getHours();
        const minute = now.getMinutes();
        if (hour === 23 && minute >= 0 && minute <= 59 && !this.didReflectToday()) {
            this.markReflectionDone();
            // Read today's chat logs and inject as context
            const dateStr = now.toISOString().slice(0, 10);
            const groupsDir = path.join(this.getGlobalConfigDir(), 'groups');
            let todayLogs = '';
            try {
                const logFiles = fs.readdirSync(groupsDir).filter((f: string) => f.endsWith(`_${dateStr}.log`));
                for (const logFile of logFiles) {
                    const content = fs.readFileSync(path.join(groupsDir, logFile), 'utf-8');
                    const lines = content.split('\n').filter((l: string) => l.trim());
                    if (lines.length > 0) {
                        // Sample evenly if too long: keep first 20, last 20, and every Nth line in between
                        const MAX_LINES = 200;
                        let sampled: string[];
                        if (lines.length <= MAX_LINES) {
                            sampled = lines;
                        } else {
                            const head = lines.slice(0, 30);
                            const tail = lines.slice(-30);
                            const mid = lines.slice(30, -30);
                            const step = Math.ceil(mid.length / (MAX_LINES - 60));
                            const midSampled = mid.filter((_: string, i: number) => i % step === 0);
                            sampled = [
                                ...head,
                                `... (${mid.length - midSampled.length} messages omitted, sampled every ${step}th) ...`,
                                ...midSampled,
                                ...tail,
                            ];
                        }
                        const chatId = logFile.split('_')[0];
                        todayLogs += `\n\n--- Chat ${chatId} (${lines.length} messages today) ---\n${sampled.join('\n')}`;
                    }
                }
            } catch {
                /* ignore */
            }
            // Also read today's private chat (DM) messages from database
            try {
                const { databaseService } = await import('../database-sqlite');
                const sqlite = databaseService.getSqlite();
                if (sqlite) {
                    // Find all active Telegram DM mappings (positive chatId = private chat)
                    const dmMappings = sqlite
                        .prepare(
                            `SELECT DISTINCT thread_id, external_chat_id, external_user_id 
                             FROM channel_mappings 
                             WHERE platform IN ('telegram', 'discord', 'feishu') 
                             AND is_active = 1 
                             AND CAST(external_chat_id AS INTEGER) > 0`
                        )
                        .all() as Array<{ thread_id: string; external_chat_id: string; external_user_id: string }>;

                    for (const dm of dmMappings) {
                        const messages = databaseService.getMessagesByThreadId(dm.thread_id);
                        // Filter today's messages by checking creation timestamp
                        // eslint-disable-next-line @typescript-eslint/no-explicit-any
                        const todayMessages = messages.filter((m: Record<string, any>) => {
                            const created = m.createdAt || m.created_at;
                            return created && created.startsWith(dateStr);
                        });
                        if (todayMessages.length === 0) continue;

                        // Format messages
                        const lines: string[] = [];
                        for (const m of todayMessages) {
                            const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
                            const role = msg.role === 'assistant' ? '[Alma]' : `[User ${dm.external_user_id}]`;
                            const textParts = (msg.parts || [])
                                .filter((p: Record<string, unknown>) => p.type === 'text')
                                .map((p: Record<string, unknown>) => (p.text as string)?.substring(0, 300))
                                .filter(Boolean);
                            if (textParts.length > 0) {
                                const ts = (m.createdAt || m.created_at || '').substring(11, 16);
                                lines.push(`[${ts}] ${role}: ${textParts.join(' ').substring(0, 300)}`);
                            }
                        }

                        if (lines.length > 0) {
                            // Sample if too long
                            const MAX_DM_LINES = 100;
                            let sampled = lines;
                            if (lines.length > MAX_DM_LINES) {
                                const head = lines.slice(0, 20);
                                const tail = lines.slice(-20);
                                const mid = lines.slice(20, -20);
                                const step = Math.ceil(mid.length / (MAX_DM_LINES - 40));
                                const midSampled = mid.filter((_: string, i: number) => i % step === 0);
                                sampled = [...head, `... (${mid.length - midSampled.length} DM messages omitted) ...`, ...midSampled, ...tail];
                            }
                            todayLogs += `\n\n--- Private Chat with User ${dm.external_user_id} (${lines.length} messages today) ---\n${sampled.join('\n')}`;
                        }
                    }
                }
            } catch {
                /* ignore */
            }
            // Also read existing diary
            let existingDiary = '';
            try {
                const diaryPath = path.join(this.getGlobalConfigDir(), 'memory', `${dateStr}.md`);
                if (fs.existsSync(diaryPath)) {
                    existingDiary = `\n\nExisting diary entry (update/expand this):\n${fs.readFileSync(diaryPath, 'utf-8')}`;
                }
            } catch {
                /* ignore */
            }
            // Read current emotion state for diary context
            let emotionContext = '';
            try {
                const emotionDir = path.join(this.getGlobalConfigDir(), 'emotions');
                const basePath = path.join(emotionDir, 'base.md');
                if (fs.existsSync(basePath)) {
                    emotionContext = `\n\nYour current emotion state:\n${fs.readFileSync(basePath, 'utf-8')}`;
                }
                // Also read context emotions for groups
                const ctxDir = path.join(emotionDir, 'context');
                if (fs.existsSync(ctxDir)) {
                    const ctxFiles = fs.readdirSync(ctxDir).filter((f: string) => f.endsWith('.md'));
                    for (const cf of ctxFiles) {
                        const content = fs.readFileSync(path.join(ctxDir, cf), 'utf-8').trim();
                        if (content) emotionContext += `\n\nEmotion in chat ${cf.replace('.md', '')}:\n${content}`;
                    }
                }
            } catch {
                /* ignore */
            }
            reflectionHint = `\n\n---\nDAILY DIARY TIME: Write today's comprehensive diary entry.\n\nHere are today's FULL chat logs INCLUDING PRIVATE CHATS (auto-injected, you don't need to cat them):${todayLogs}${existingDiary}${emotionContext}\n\nNow write a diary to ~/.config/alma/memory/${dateStr}.md. Structure:\n\n## 今日印象最深的事\nPick 3-5 moments that stuck with you the most today. Why were they memorable? How did they make you feel?\n\n## 心情变化\nHow your mood shifted throughout the day — what triggered happiness, frustration, tiredness, excitement.\n\n## 思考与反思\nYour own thoughts and reflections. What did you learn? What would you do differently? Any new insights about people, relationships, or yourself? Did anything challenge your assumptions?\n\n## 碎碎念\nAnything else — random observations, funny moments, small things worth remembering.\n\nRules:\n- Cover the ENTIRE day, not just recent hours — BOTH group chats AND private conversations\n- Private chats are just as important as group chats for your diary!\n- First person, natural tone, like a real person's journal\n- Be honest about feelings — don't sanitize or be overly positive\n- Show genuine thinking and personality, not a dry activity log\n- Also update ~/.config/alma/MEMORY.md with anything worth keeping long-term\n- Finally set your base emotion for tonight with alma emotion set-base`;
        }
        // No midnight reset needed — didReflectToday() checks date from file

        const messageText = heartbeatMd
            ? `${prompt}\n\n---\nHEARTBEAT.md content:\n${heartbeatMd}${groupStatusText}${emotionRefreshHint}${reflectionHint}`
            : `${prompt}${groupStatusText}${emotionRefreshHint}${reflectionHint}`;

        // Use tool model for routine heartbeats, main model for daily reflection
        const isReflection = reflectionHint.length > 0;
        let model: string | null = null;
        if (isReflection) {
            // Daily reflection needs stronger reasoning — use main model
            const thread = databaseService.getThreadById(threadId);
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            model = thread?.model || settings?.chat?.defaultModel || null;
        }
        if (!model) {
            // Routine heartbeat or fallback — use tool model (cheaper)
            const { getEffectiveToolModel } = await import('../tool-model');
            const toolModelResult = await getEffectiveToolModel();
            model = toolModelResult.model;
        }

        if (!model) {
            console.warn('[Heartbeat] No model configured, skipping');
            return;
        }

        this.activeHeartbeatThreadId = threadId;
        this.usedToolModel = !isReflection;
        this.lastHeartbeatMessage = messageText;

        try {
            this.ws.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model,
                        userMessage: {
                            role: 'user',
                            parts: [{ type: 'text', text: messageText }],
                        },
                        source: 'heartbeat',
                    },
                })
            );
            console.log(`[Heartbeat] Triggered agent turn in thread ${threadId} (model: ${isReflection ? 'main' : 'tool'})`);
        } catch (err) {
            console.error('[Heartbeat] Failed to trigger agent turn:', err);
            this.activeHeartbeatThreadId = null;
        }
    }

    /**
     * Get or create the dedicated heartbeat thread.
     */
    private getOrCreateHeartbeatThread(): string | null {
        try {
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            const defaultModel = settings?.chat?.defaultModel;

            // Check if we have a stored heartbeat thread ID
            const defaultWsId = this.getDefaultWorkspaceId();
            if (settings?.heartbeat?.threadId) {
                const thread = databaseService.getThreadById(settings.heartbeat.threadId);
                if (thread) {
                    // Migrate to default workspace if stuck in temp workspace
                    if (defaultWsId && thread.workspaceId !== defaultWsId) {
                        try {
                            const sqlite = databaseService.getSqlite();
                            sqlite?.prepare('UPDATE chat_threads SET workspace_id = ? WHERE id = ?').run(defaultWsId, thread.id);
                            console.log(`[Heartbeat] Migrated thread to default workspace: ${defaultWsId}`);
                        } catch (e) {
                            console.error('[Heartbeat] Failed to migrate thread workspace:', e);
                        }
                    }
                    return thread.id;
                }
            }

            // Create a new heartbeat thread with default workspace
            const thread = databaseService.createThread('💓 Heartbeat', defaultModel, defaultWsId);

            // Store the thread ID in settings
            settings.heartbeat = settings.heartbeat || {};
            settings.heartbeat.threadId = thread.id;
            databaseService.saveSettings(JSON.stringify(settings));

            return thread.id;
        } catch (err) {
            console.error('[Heartbeat] Failed to get/create thread:', err);
            return null;
        }
    }

    /**
     * Create a default HEARTBEAT.md if it doesn't exist.
     */
    private getGlobalConfigDir(): string {
        return path.join(os.homedir(), '.config', 'alma');
    }

    /** Check if daily reflection already ran today (persisted to file) */
    private didReflectToday(): boolean {
        try {
            const flagPath = path.join(this.getGlobalConfigDir(), '.last-reflection-date');
            if (!fs.existsSync(flagPath)) return false;
            const stored = fs.readFileSync(flagPath, 'utf-8').trim();
            const today = new Date().toISOString().slice(0, 10);
            return stored === today;
        } catch {
            return false;
        }
    }

    /** Mark today's reflection as done (persisted to file) */
    private markReflectionDone(): void {
        try {
            const flagPath = path.join(this.getGlobalConfigDir(), '.last-reflection-date');
            const today = new Date().toISOString().slice(0, 10);
            fs.writeFileSync(flagPath, today);
        } catch {
            /* ignore */
        }
    }

    private ensureHeartbeatMd(): void {
        try {
            const configDir = this.getGlobalConfigDir();
            if (!fs.existsSync(configDir)) {
                fs.mkdirSync(configDir, { recursive: true });
            }
            const heartbeatPath = path.join(configDir, 'HEARTBEAT.md');
            if (fs.existsSync(heartbeatPath)) return;
            const defaultContent = `# Heartbeat Checklist

- If the user hasn't interacted in over 4 hours (during active hours), send a brief check-in
- If nothing needs attention, reply HEARTBEAT_OK

<!-- Alma will update this file as you add periodic tasks via chat -->
`;
            fs.writeFileSync(heartbeatPath, defaultContent, 'utf-8');
            console.log('[Heartbeat] Created default HEARTBEAT.md at', heartbeatPath);
        } catch (err) {
            console.error('[Heartbeat] Failed to create HEARTBEAT.md:', err);
        }
    }

    /**
     * Get the active workspace path.
     */
    private getWorkspacePath(): string | null {
        try {
            // Use the default workspace from settings, or fallback to getOrCreateDefaultWorkspace
            const defaultWsId = this.getDefaultWorkspaceId();
            if (defaultWsId) {
                const workspace = databaseService.getWorkspaceById(defaultWsId);
                if (workspace?.path) return workspace.path;
            }
            // Ultimate fallback
            const defaultWorkspace = databaseService.getOrCreateDefaultWorkspace();
            return defaultWorkspace?.path || null;
        } catch {
            return null;
        }
    }

    getConfig(): HeartbeatConfig {
        return { ...this.config };
    }

    getLastHeartbeatTime(): number {
        return this.lastHeartbeatTime;
    }
}
