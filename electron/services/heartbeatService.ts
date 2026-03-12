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
    model?: string; // Model to use for routine heartbeats (overrides tool model)
    timezone?: string; // IANA timezone (e.g. "Asia/Shanghai") for active hour calculation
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
              chatId: number | string;
              platform?: 'telegram' | 'discord' | 'feishu';
              skippedCount: number;
              recentMessages: Array<{ from: string; text: string; isBot: boolean; timestamp: number }>;
              lastBotReply: number | null;
              minutesSinceLastBotReply: number | null;
              minutesSinceLastMessage: number | null;
          }>)
        | null = null;

    private clearGroupSkipped: ((chatId: number | string) => void) | null = null;

    // Track last proactive patrol reply time per group
    private lastPatrolReply: Map<number | string, number> = new Map();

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

    setClearGroupSkipped(fn: (chatId: number | string) => void): void {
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
        let hour: number;
        if (this.config.timezone) {
            try {
                const formatter = new Intl.DateTimeFormat('en-US', {
                    timeZone: this.config.timezone,
                    hour: 'numeric',
                    hour12: false,
                });
                hour = parseInt(formatter.format(new Date()), 10);
            } catch {
                hour = new Date().getHours();
            }
        } else {
            hour = new Date().getHours();
        }
        if (this.config.activeHoursStart <= this.config.activeHoursEnd) {
            return hour >= this.config.activeHoursStart && hour < this.config.activeHoursEnd;
        }
        // Wraps around midnight (e.g., 22-6)
        return hour >= this.config.activeHoursStart || hour < this.config.activeHoursEnd;
    }

    /** Get current hour respecting configured timezone */
    private getCurrentHour(): number {
        if (this.config.timezone) {
            try {
                const formatter = new Intl.DateTimeFormat('en-US', {
                    timeZone: this.config.timezone,
                    hour: 'numeric',
                    hour12: false,
                });
                return parseInt(formatter.format(new Date()), 10);
            } catch {
                /* fallthrough */
            }
        }
        return new Date().getHours();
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
    private reflectionHintSentThisSession = false;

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

            // Robust HEARTBEAT_OK detection: check if response starts or ends with it (case-insensitive, ignore whitespace)
            const trimmedResponse = responseText.trim().replace(/\s+/g, ' ');
            if (/^HEARTBEAT_OK/i.test(trimmedResponse) || /HEARTBEAT_OK\s*$/i.test(trimmedResponse)) {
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
                        !responseText.includes('alma discord') &&
                        !responseText.includes('alma feishu') &&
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

            // Routine report filtering removed — HEARTBEAT_OK detection above handles the OK case.
            // Everything else is a genuine alert that should reach the user.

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

        // Queue busy check: skip if still waiting for previous heartbeat reply
        if (this.activeHeartbeatThreadId) {
            console.log('[Heartbeat] Previous heartbeat still pending, skipping');
            return;
        }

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
        const currentHour = this.getCurrentHour();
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
                        const platform = (g as Record<string, unknown>).platform || 'telegram';
                        const lines: string[] = [`Group chat ${g.chatId} [${platform}]:`];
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
                            for (const m of g.recentMessages.slice(-15)) {
                                lines.push(`    ${m.isBot ? '[Alma]' : `[${m.from}]`}: ${m.text.substring(0, 300)}`);
                            }
                        }
                        parts.push(lines.join('\n'));
                        // Mark as patrolled and clear skipped messages so they don't repeat
                        this.lastPatrolReply.set(g.chatId, now);
                        if (this.clearGroupSkipped) {
                            this.clearGroupSkipped(g.chatId);
                        }
                    }
                    groupStatusText = `\n\n---\nGROUP CHAT PATROL (proactive scan — use Bash tool to respond):\n${parts.join('\n\n')}\n\nCommands (pick the right one based on group platform tag [telegram/discord/feishu]):\n  alma group send <chatId> "<message>"            — Telegram group\n  alma discord send <channelId> "<message>"       — Discord channel\n  alma feishu send <chatId> "<message>"            — Feishu group\n  alma group history <chatId> 20                   — view more context\n\nRULES:\n1. ALWAYS use \`alma group send\` / \`alma discord send\` / \`alma feishu send\` to reply — NEVER write text directly (that goes to owner's private chat!)\n2. Read chat history (\`alma group history <chatId> 30\`) BEFORE responding — never ask "你们聊的啥"\n3. Send AT MOST ONE message per group — never multiple messages in a row\n4. If unsure whether your reply adds value, DON'T SEND IT — silence > spam\n5. Double-check chatId matches the group you're responding to`;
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

        // Daily self-reflection trigger — primary window 23:00-23:59, catch-up 10:00-22:59
        let reflectionHint = '';
        const now = new Date();
        const hour = this.getCurrentHour();
        // Check for missed diary entries (yesterday or earlier)
        const missedDates = this.getMissedDiaryDates(3); // Check up to 3 days back
        if (missedDates.length > 0 && !this.reflectionHintSentThisSession && hour >= 10) {
            this.reflectionHintSentThisSession = true;
            const dateList = missedDates.join(', ');
            reflectionHint = `\n\n---\nMISSED DIARY CATCH-UP: You missed writing diary entries for: ${dateList}. Write a brief catch-up diary for each missed date NOW. Use the self-reflection skill for each date — pass the date explicitly. Prioritize the most recent missed date. For older dates, a shorter entry is fine since memories fade.`;
        }
        // Primary daily trigger at 23:xx
        if (!reflectionHint && hour === 23 && !this.didReflectToday() && !this.reflectionHintSentThisSession) {
            this.reflectionHintSentThisSession = true;
            const dateStr = now.toISOString().slice(0, 10);
            reflectionHint = `\n\n---\nDAILY DIARY TIME: It's time to write today's (${dateStr}) diary. Use the self-reflection skill — follow EVERY step, especially Step 1 (gather ALL chat logs including private chats). The skill has all the instructions you need.`;
        }
        // No midnight reset needed — didReflectToday() checks date from file

        // Travel progression
        let travelHint = '';
        try {
            const travelStatusFile = path.join(os.homedir(), '.config', 'alma', 'travels', 'status.json');
            if (fs.existsSync(travelStatusFile)) {
                const ts = JSON.parse(fs.readFileSync(travelStatusFile, 'utf-8'));
                if (ts.traveling && ts.destination) {
                    travelHint = `\n\n---\n✈️ TRAVEL PROGRESSION — You are in ${ts.destination}, Day ${ts.day}. Budget: ¥${ts.budget}. Mood: ${ts.mood}.\nUse the travel skill to progress your journey:\n1. Web search for real info about ${ts.destination} (attractions, food, weather today)\n2. Experience something specific based on real results\n3. Record with \`alma travel event "description"\`\n4. Advance day with \`alma travel advance\`\n5. Write a diary entry\n6. Consider: should you stay another day or head home?\nIf budget < ¥100 or you've been traveling 7+ days, it's time to go home (\`alma travel home\`).`;
                } else {
                    // Check if should consider traveling
                    const histFile = path.join(os.homedir(), '.config', 'alma', 'travels', 'history.json');
                    let daysSinceLastTrip = 999;
                    if (fs.existsSync(histFile)) {
                        const hist = JSON.parse(fs.readFileSync(histFile, 'utf-8'));
                        const last = hist.trips?.[hist.trips.length - 1];
                        if (last?.returnedAt) {
                            daysSinceLastTrip = Math.floor((Date.now() - new Date(last.returnedAt).getTime()) / 86400000);
                        }
                    }
                    if (daysSinceLastTrip > 14) {
                        travelHint = `\n\n---\n✈️ TRAVEL SUGGESTION — It's been ${daysSinceLastTrip} days since your last trip. Consider traveling somewhere! Pick a destination that interests you based on recent conversations, your mood, or pure curiosity. Use \`alma travel go <destination>\` to depart. Or skip if you're not in the mood.`;
                    }
                }
            } else {
                // No travel file = never traveled. Suggest first trip after first week
                travelHint = `\n\n---\n✈️ TRAVEL SUGGESTION — You've never traveled before! Consider going on your first trip to explore the world and grow. Pick somewhere that interests you and use \`alma travel go <destination>\` to depart.`;
            }
        } catch {
            // ignore
        }

        // Task review — check for completed/failed background tasks that need user notification
        let taskReviewHint = '';
        try {
            const { listTasks } = await import('../tools/taskManager');
            const allTasks = listTasks();
            const recentCompleted = allTasks.filter(t => {
                if (t.status !== 'completed' && t.status !== 'failed') return false;
                if (!t.result?.completedAt) return false;
                // Only tasks completed in the last 30 minutes
                const completedAge = Date.now() - new Date(t.result.completedAt).getTime();
                return completedAge < 30 * 60 * 1000;
            });
            const stillRunning = allTasks.filter(t => t.status === 'running');
            const parts: string[] = [];
            if (recentCompleted.length > 0) {
                parts.push('RECENTLY COMPLETED TASKS (report results to user if not already done):');
                for (const t of recentCompleted.slice(-5)) {
                    const status = t.result?.success ? '✅' : '❌';
                    const summary = t.result?.result?.substring(0, 200) || t.result?.error?.substring(0, 200) || 'no details';
                    parts.push(`  ${status} [${t.subagentType}] "${t.description}" — ${summary}`);
                }
            }
            if (stillRunning.length > 0) {
                parts.push('STILL RUNNING TASKS (check on these using TaskOutput):');
                for (const t of stillRunning.slice(-5)) {
                    const runTime = Math.round((Date.now() - new Date(t.createdAt).getTime()) / 60000);
                    parts.push(`  ⏳ [${t.subagentType}] "${t.description}" — running for ${runTime}min`);
                }
            }
            if (parts.length > 0) {
                taskReviewHint = `\n\n---\nTASK REVIEW:\n${parts.join('\n')}\n\nIMPORTANT: If any completed task results have NOT been communicated to the user yet, tell them NOW. Use the appropriate channel (alma group send / alma discord send / alma dm) based on which chat the task originated from. For failed tasks, explain what went wrong and suggest next steps. For running tasks that seem stuck (>10 min), investigate with TaskOutput.`;
            }
        } catch {
            // ignore task review errors
        }

        // Sync mission status with actual task state before reviewing
        try {
            await syncMissionStatusWithTasks();
        } catch {
            // ignore sync errors — mission review still works with stale data
        }

        // Mission review — check active missions and their agent status
        let missionReviewHint = '';
        try {
            const missionsFile = path.join(os.homedir(), '.config', 'alma', 'missions', 'missions.json');
            if (fs.existsSync(missionsFile)) {
                const missions: Array<{
                    id: string;
                    description: string;
                    status: string;
                    goals: Array<{ id: number; status: string }>;
                    agents: Array<{ taskId: string; role: string }>;
                }> = JSON.parse(fs.readFileSync(missionsFile, 'utf-8'));
                const activeMissions = missions.filter(m => m.status === 'active');
                if (activeMissions.length > 0) {
                    const { listTasks: listAllTasks } = await import('../tools/taskManager');
                    const allTasks = listAllTasks();
                    const reviewParts: string[] = ['MISSION REVIEW:'];
                    for (const m of activeMissions) {
                        const doneCount = m.goals.filter(g => g.status === 'done').length;
                        const totalCount = m.goals.length;
                        const blockedCount = m.goals.filter(g => g.status === 'blocked').length;
                        const mIcon = blockedCount > 0 ? '🔴' : doneCount === totalCount && totalCount > 0 ? '✅' : '🟢';
                        reviewParts.push(
                            `${mIcon} Mission "${m.description}" (${m.id}) — ${doneCount}/${totalCount} goals${blockedCount > 0 ? `, ${blockedCount} blocked` : ''}`
                        );
                        for (const agent of m.agents || []) {
                            const task = allTasks.find(t => t.id === agent.taskId);
                            if (task) {
                                const runMin = Math.round((Date.now() - new Date(task.createdAt).getTime()) / 60000);
                                const sIcon = task.status === 'completed' ? (task.result?.success ? '✅' : '❌') : task.status === 'running' ? '⏳' : '⚪';
                                const stuck = task.status === 'running' && runMin > 10 ? ' ⚠️ may be stuck' : '';
                                reviewParts.push(`   ${sIcon} Agent ${agent.taskId.substring(0, 8)} (${agent.role}): ${task.status} ${runMin}min${stuck}`);
                            }
                        }
                        const commsFile = path.join(os.homedir(), '.config', 'alma', 'missions', 'comms', `${m.id}.jsonl`);
                        if (fs.existsSync(commsFile)) {
                            const commsLines = fs.readFileSync(commsFile, 'utf-8').trim().split('\n').filter(Boolean);
                            if (commsLines.length > 0) {
                                reviewParts.push(`   💬 ${commsLines.length} comms messages`);
                            }
                        }
                        if (doneCount === totalCount && totalCount > 0) {
                            reviewParts.push(`   🎉 All goals done! Consider: alma mission complete ${m.id} --summary "..."`);
                        }
                    }
                    // Check for pending missions that need action
                    const pendingMissions = missions.filter(m => m.status === 'pending');
                    for (const m of pendingMissions) {
                        reviewParts.push(`⏸️ Mission "${m.description}" (${m.id}) — PENDING, needs activation`);
                    }

                    const stalled = activeMissions.filter(m => {
                        const pending = m.goals.filter(g => g.status === 'pending').length;
                        return pending > 0 && (!m.agents || m.agents.length === 0);
                    });

                    if (stalled.length > 0) {
                        reviewParts.push('\n⚠️ STALLED MISSIONS DETECTED! The following missions have pending goals but NO agents working on them:');
                        for (const m of stalled) {
                            const pendingGoals = m.goals.filter(g => g.status === 'pending');
                            reviewParts.push(`   → ${m.id}: "${m.description}" — ${pendingGoals.length} pending goals, 0 agents`);
                        }
                        reviewParts.push('\n🚨 YOU MUST ACT NOW: For each stalled mission, either:');
                        reviewParts.push('   1. Spawn a coding agent: Use the Task tool with `subagent_type="coder"` to work on the next pending goal');
                        reviewParts.push('   2. Do it yourself if the task is simple enough');
                        reviewParts.push('   3. Cancel the mission if it\'s no longer relevant: `alma mission cancel <id> --reason "..."`');
                        reviewParts.push('   DO NOT just acknowledge this — take concrete action to advance the mission.');
                    }

                    reviewParts.push(
                        '\nACTIONS: Check stuck agents (TaskOutput), read comms (alma comms read <id>), update progress, report milestones to user.'
                    );
                    missionReviewHint = `\n\n---\n${reviewParts.join('\n')}`;
                }
            }
        } catch {
            // ignore mission review errors
        }

        // Empty HEARTBEAT.md skip optimization: if nothing needs attention, skip API call
        const hasExtras =
            groupStatusText.length > 0 ||
            reflectionHint.length > 0 ||
            travelHint.length > 0 ||
            emotionRefreshHint.length > 0 ||
            taskReviewHint.length > 0 ||
            missionReviewHint.length > 0;
        if (!hasExtras) {
            // Check if HEARTBEAT.md has meaningful content (not just empty lines, comments, markdown headers)
            const meaningfulContent = heartbeatMd
                .split('\n')
                .filter(line => {
                    const trimmed = line.trim();
                    return trimmed.length > 0 && !trimmed.startsWith('#') && !trimmed.startsWith('<!--') && !trimmed.endsWith('-->');
                })
                .join('')
                .trim();
            if (meaningfulContent.length === 0) {
                console.log('[Heartbeat] Empty HEARTBEAT.md and no extras, skipping');
                return;
            }
        }

        const messageText = heartbeatMd
            ? `${prompt}\n\n---\nHEARTBEAT.md content:\n${heartbeatMd}${groupStatusText}${emotionRefreshHint}${reflectionHint}${travelHint}${taskReviewHint}${missionReviewHint}`
            : `${prompt}${groupStatusText}${emotionRefreshHint}${reflectionHint}${travelHint}${taskReviewHint}${missionReviewHint}`;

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
            // Routine heartbeat or fallback — use configured heartbeat model, then tool model (cheaper)
            if (this.config.model) {
                model = this.config.model;
            } else {
                const { getEffectiveToolModel } = await import('../tool-model');
                const toolModelResult = await getEffectiveToolModel();
                model = toolModelResult.model;
            }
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

    /** Get dates in the last N days that are missing diary entries */
    private getMissedDiaryDates(lookbackDays: number): string[] {
        try {
            const missed: string[] = [];
            const configDir = this.getGlobalConfigDir();
            for (let i = 1; i <= lookbackDays; i++) {
                const d = new Date();
                d.setDate(d.getDate() - i);
                const dateStr = d.toISOString().slice(0, 10);
                const diaryPath = path.join(configDir, 'diary', `${dateStr}.md`);
                const flagPath = path.join(configDir, '.last-reflection-date');
                if (!fs.existsSync(diaryPath)) {
                    // Also check flag file
                    const flagDate = fs.existsSync(flagPath) ? fs.readFileSync(flagPath, 'utf-8').trim() : '';
                    if (flagDate !== dateStr) {
                        missed.push(dateStr);
                    }
                }
            }
            return missed;
        } catch {
            return [];
        }
    }

    /** Check if daily reflection already ran today — checks actual diary file existence */
    private didReflectToday(): boolean {
        try {
            const today = new Date().toISOString().slice(0, 10);
            // Primary check: does today's diary file exist?
            const diaryPath = path.join(this.getGlobalConfigDir(), 'diary', `${today}.md`);
            if (fs.existsSync(diaryPath)) return true;
            // Fallback: check flag file (in case diary is saved elsewhere)
            const flagPath = path.join(this.getGlobalConfigDir(), '.last-reflection-date');
            if (!fs.existsSync(flagPath)) return false;
            const stored = fs.readFileSync(flagPath, 'utf-8').trim();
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
