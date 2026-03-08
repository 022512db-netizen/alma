/**
 * AutoMissionService — Automatically creates missions when users send multi-step tasks.
 *
 * Runs a lightweight LLM analysis on each user message to determine if it qualifies
 * for auto-mission creation. If so, creates the mission with goals and returns the
 * mission info for injection into the conversation context.
 *
 * This ensures Mission Control always has real data without relying on the AI
 * to follow prompt instructions for mission creation.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { generateText } from 'ai';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { getAIModelByProviderId } from '../ai-model';

// --- Types ---

interface MissionGoal {
    id: number;
    text: string;
    status: 'pending' | 'in-progress' | 'done' | 'blocked';
    note?: string;
}

interface Mission {
    id: string;
    description: string;
    status: 'pending' | 'active' | 'completed' | 'cancelled';
    goals: MissionGoal[];
    agents: Array<{ taskId: string; role: string; assignedAt: string; goalId?: number }>;
    logs: Array<{ text: string; at: string; type?: string; agent?: string }>;
    createdAt: string;
    updatedAt: string;
    completedAt: string | null;
    summary: string | null;
    threadId?: string; // originating chat thread
}

interface AutoMissionResult {
    created: boolean;
    mission?: Mission;
    reason?: string; // why it was/wasn't created
}

interface AnalysisResult {
    shouldCreate: boolean;
    description?: string;
    goals?: string[];
    reason: string;
}

// --- Constants ---

const ANALYSIS_PROMPT = `You are a task classifier. Analyze the user's message and determine if it describes a multi-step task that should be tracked as a "mission" (a project with multiple goals).

CREATE a mission when ANY of these apply:
- Task requires 2+ distinct steps (e.g., "add a feature and write tests")
- Task involves code changes across multiple files
- Task requires research + action (investigate then fix)
- Task is open-ended or exploratory (optimize, improve, clean up)
- Task will take significant effort to complete
- Task involves implementing a new feature, fixing a complex bug, or refactoring

Do NOT create a mission for:
- Simple questions or lookups (weather, translations, "what is X")
- One-line fixes or trivial changes
- Greetings or casual conversation
- Asking about status or progress of existing work
- Messages that are follow-ups to ongoing work (not new tasks)

Respond with ONLY a JSON object (no markdown, no explanation):
{
  "shouldCreate": true/false,
  "description": "concise mission description (if shouldCreate=true)",
  "goals": ["goal 1", "goal 2", ...] (if shouldCreate=true, 2-6 goals),
  "reason": "brief explanation of decision"
}`;

// --- File I/O ---

function getMissionsDir(): string {
    return path.join(os.homedir(), '.config', 'alma', 'missions');
}

function getMissionsPath(): string {
    return path.join(getMissionsDir(), 'missions.json');
}

function readMissions(): Mission[] {
    try {
        const p = getMissionsPath();
        if (!fs.existsSync(p)) return [];
        return JSON.parse(fs.readFileSync(p, 'utf-8'));
    } catch {
        return [];
    }
}

function writeMissions(missions: Mission[]): void {
    try {
        const dir = getMissionsDir();
        if (!fs.existsSync(dir)) fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(getMissionsPath(), JSON.stringify(missions, null, 2), 'utf-8');
    } catch (err) {
        console.error('[AutoMission] Failed to write missions:', err);
    }
}

// --- Core Logic ---

/**
 * Analyze user message with a lightweight LLM to determine if it's a multi-step task.
 */
async function analyzeMessage(userMessage: string, contextMessages?: Array<{ role: string; text: string }>): Promise<AnalysisResult> {
    const toolModelResult = await getEffectiveToolModel();
    const toolModelString = toolModelResult.model ?? undefined;

    if (!toolModelString) {
        return { shouldCreate: false, reason: 'No tool model configured' };
    }

    const parsedModel = parseModelString(toolModelString);
    if (!parsedModel) {
        return { shouldCreate: false, reason: 'Invalid tool model format' };
    }

    const { providerId, modelId } = parsedModel;
    const aiModel = await getAIModelByProviderId(providerId, modelId);
    if (!aiModel) {
        return { shouldCreate: false, reason: 'Tool model provider not available' };
    }

    try {
        // Build prompt with optional context
        let prompt: string;
        if (contextMessages && contextMessages.length > 0) {
            const contextStr = contextMessages
                .slice(-4) // Last 4 messages for context
                .map(m => `${m.role}: ${m.text}`)
                .join('\n\n');
            prompt = `Previous conversation:\n${contextStr}\n\nLatest user message: "${userMessage}"`;
        } else {
            prompt = `User message: "${userMessage}"`;
        }

        const result = await generateText({
            model: aiModel,
            system: ANALYSIS_PROMPT,
            prompt,
        });

        const responseText = result.text.trim();
        const jsonMatch = responseText.match(/\{[\s\S]*\}/);
        if (!jsonMatch) {
            return { shouldCreate: false, reason: 'Failed to parse LLM response' };
        }

        const parsed = JSON.parse(jsonMatch[0]) as AnalysisResult;
        return {
            shouldCreate: !!parsed.shouldCreate,
            description: parsed.description,
            goals: parsed.goals,
            reason: parsed.reason || 'LLM analysis',
        };
    } catch (err) {
        console.error('[AutoMission] Analysis failed:', err);
        return { shouldCreate: false, reason: `Analysis error: ${err}` };
    }
}

/**
 * Create a mission from analysis results.
 */
function createMission(description: string, goals: string[], threadId?: string): Mission {
    const id = 'm-' + Date.now().toString(36);
    const now = new Date().toISOString();

    const mission: Mission = {
        id,
        description,
        status: 'pending',
        goals: goals.map((text, i) => ({
            id: i + 1,
            text,
            status: 'pending' as const,
        })),
        agents: [],
        logs: [
            {
                text: 'Mission auto-created from user task',
                at: now,
                type: 'auto-created',
            },
        ],
        createdAt: now,
        updatedAt: now,
        completedAt: null,
        summary: null,
        ...(threadId ? { threadId } : {}),
    };

    const missions = readMissions();
    missions.push(mission);
    writeMissions(missions);

    console.log(`[AutoMission] Created mission ${id}: "${description}" with ${goals.length} goals`);
    return mission;
}

/**
 * Main entry point: analyze a user message and auto-create a mission if appropriate.
 *
 * This runs asynchronously and should not block the chat response.
 * Returns the created mission info (if any) for context injection.
 */
export async function maybeCreateMission(
    userMessage: string,
    threadId?: string,
    contextMessages?: Array<{ role: string; text: string }>
): Promise<AutoMissionResult> {
    try {
        // Skip very short messages (unlikely to be multi-step tasks)
        if (userMessage.trim().length < 10) {
            return { created: false, reason: 'Message too short' };
        }

        // Auto-cleanup stale missions before checking limit
        const existing = readMissions();
        const activeMissions = existing.filter(m => m.status === 'active' || m.status === 'pending');
        const now = Date.now();
        const STALE_THRESHOLD_MS = 24 * 60 * 60 * 1000; // 24 hours
        let cleaned = 0;
        for (const m of activeMissions) {
            const updatedAt = new Date(m.updatedAt).getTime();
            const isStale = now - updatedAt > STALE_THRESHOLD_MS;
            const hasProgress = m.goals.some((g: MissionGoal) => g.status === 'done' || g.status === 'in-progress');
            // Cancel missions that are stale AND have no progress at all
            if (isStale && !hasProgress) {
                m.status = 'cancelled';
                m.updatedAt = new Date().toISOString();
                m.summary = 'Auto-cancelled: no progress for 24+ hours';
                cleaned++;
                console.log(`[AutoMission] Auto-cancelled stale mission ${m.id}: "${m.description}"`);
            }
        }
        if (cleaned > 0) {
            writeMissions(existing);
        }

        // Re-check active count after cleanup
        const stillActive = existing.filter(m => m.status === 'active' || m.status === 'pending');
        if (stillActive.length >= 5) {
            return { created: false, reason: `Too many active missions (${stillActive.length}). Use \`alma mission list\` to review and cancel stale ones.` };
        }

        // Analyze with LLM
        const analysis = await analyzeMessage(userMessage, contextMessages);

        if (!analysis.shouldCreate || !analysis.description || !analysis.goals?.length) {
            console.log(`[AutoMission] Skipped: ${analysis.reason}`);
            return { created: false, reason: analysis.reason };
        }

        // Ensure at least 2 goals (single-step tasks don't need missions)
        if (analysis.goals.length < 2) {
            return { created: false, reason: 'Only one goal detected, not a multi-step task' };
        }

        // Create the mission
        const mission = createMission(analysis.description, analysis.goals, threadId);

        return {
            created: true,
            mission,
            reason: analysis.reason,
        };
    } catch (err) {
        console.error('[AutoMission] Error:', err);
        return { created: false, reason: `Error: ${err}` };
    }
}

/**
 * Find active/pending missions linked to a specific thread.
 */
export function getMissionsForThread(threadId: string): Mission[] {
    return readMissions().filter(m => m.threadId === threadId && (m.status === 'active' || m.status === 'pending'));
}

/**
 * Generate a system prompt snippet informing the AI about an auto-created mission.
 * This is injected into the conversation so the AI knows about the mission
 * and can update it as work progresses.
 */
export function getMissionContextSnippet(mission: Mission): string {
    const goalsStr = mission.goals.map(g => `  ${g.id}. ${g.text}`).join('\n');

    return `\n\n📋 AUTO-CREATED MISSION — A mission has been automatically created for this task. You do NOT need to create one yourself.
Mission ID: ${mission.id}
Description: ${mission.description}
Goals:
${goalsStr}

As you work, update progress with: \`alma mission progress ${mission.id} --goal <num> --status done\`
When finished: \`alma mission complete ${mission.id} --summary "what was accomplished"\`
Do NOT create a duplicate mission for this task.`;
}
