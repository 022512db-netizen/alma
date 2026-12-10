import { generateText } from 'ai';
import { getEffectiveToolModel } from './tool-model';
import { parseModelString } from './model-utils';
import { getAIModelByProviderId } from './ai-model';
import { type Skill } from './skills/skillsManager';
import { goSkillAnalysisOn, runSkillAnalysisInGo } from './go-skill-analysis';

export interface SkillAnalysisResult {
    skillIds: string[];
    reasoning?: string;
}

export interface SkillInfo {
    id: string;
    name: string;
    description: string;
}

export interface ContextMessage {
    role: 'user' | 'assistant';
    text: string;
}

export interface SkillAnalysisProgress {
    stage: 'analyzing' | 'selecting' | 'ready';
    message: string;
    selectedSkills?: string[]; // Skill IDs
}

function buildSkillAnalysisPrompt(skills: SkillInfo[]): string {
    const skillDescriptions = skills.map(skill => `- ${skill.name} (id: ${skill.id}): ${skill.description}`).join('\n');

    return `You are a skill selection assistant. Your task is to analyze the user's message and determine which skills would be helpful for the AI assistant to complete the user's request.

Available skills:
${skillDescriptions}

Based on the user's message, select the skills that are most relevant to helping with the user's request. Return your response as a JSON object with:
- "skillIds": an array of skill IDs that should be enabled
- "reasoning": a brief explanation of why these skills were selected (optional)

Guidelines:
1. Only select skills that are clearly relevant to the user's request
2. For simple chat/questions that don't require specialized knowledge, return an empty array
3. Be conservative - only include skills that are likely needed
4. Match skills based on their description and what the user is asking for
5. If the user mentions a skill by name (e.g., "/commit" or "use the commit skill"), include that skill

Example responses:
- User asks "Hello, how are you?": {"skillIds": [], "reasoning": "Simple conversation, no skills needed"}
- User asks to create a commit: {"skillIds": ["<commit-skill-id>"], "reasoning": "User wants to create a git commit"}
- User asks about creating a presentation: {"skillIds": ["<pptx-skill-id>"], "reasoning": "User needs help with presentations"}`;
}

export interface AnalyzeSkillsOptions {
    userMessage: string;
    onProgress?: (progress: SkillAnalysisProgress) => void;
    contextMessages?: ContextMessage[];
    skills: SkillInfo[];
    modelOverride?: string; // Optional model override in format "providerId:modelId"
}

export async function analyzeSkillsForMessage(
    userMessage: string,
    skills: SkillInfo[],
    onProgress?: (progress: SkillAnalysisProgress) => void,
    contextMessages?: ContextMessage[],
    modelOverride?: string
): Promise<SkillAnalysisResult> {
    console.log('[SkillAnalysis] Starting analysis with', skills.length, 'skills');
    console.log('[SkillAnalysis] Available skills:', skills.map(s => `${s.name} (${s.id})`).join(', '));
    console.log('[SkillAnalysis] User message:', userMessage.substring(0, 100));

    // If no skills available, return empty result
    if (skills.length === 0) {
        console.log('[SkillAnalysis] No skills available, returning empty result');
        return { skillIds: [], reasoning: 'No skills available' };
    }

    // Get the tool model (use override if provided)
    let toolModelString: string | undefined;
    if (modelOverride) {
        toolModelString = modelOverride;
    } else {
        const toolModelResult = await getEffectiveToolModel();
        toolModelString = toolModelResult.model ?? undefined;
    }

    if (!toolModelString) {
        console.warn('No tool model configured, returning empty skills');
        return { skillIds: [], reasoning: 'No tool model configured' };
    }

    const parsedModel = parseModelString(toolModelString);
    if (!parsedModel) {
        console.warn('Invalid tool model format:', toolModelString);
        return { skillIds: [], reasoning: 'Invalid tool model format' };
    }

    const { providerId, modelId } = parsedModel;

    // go-bridge(skill-analysis): Go builds the model and asks it; a plugin
    // provider, or a request Go does not send, comes back here.
    if (goSkillAnalysisOn() && !providerId.startsWith('plugin:')) {
        try {
            const viaGo = await runSkillAnalysisInGo({ message: userMessage, skills, context: contextMessages ?? [], model: toolModelString }, onProgress);
            if (viaGo) return viaGo;
        } catch (error) {
            console.warn('[GoSkillAnalysis] bridge failed, analyzing here:', error);
        }
    }

    // Get AI model (handles both database and plugin providers)
    const aiModel = await getAIModelByProviderId(providerId, modelId, { minimalReasoning: true });
    if (!aiModel) {
        console.warn('Tool model provider not found, disabled, or not authenticated');
        return { skillIds: [], reasoning: 'Tool model provider not available' };
    }

    // Report analyzing stage
    onProgress?.({
        stage: 'analyzing',
        message: 'Analyzing your request for relevant skills...',
    });

    // Build skill ID set and maps for validation
    const skillIdSet = new Set(skills.map(s => s.id));
    // Map from skill name (lowercase) to skill ID for fuzzy matching
    const skillNameToId = new Map(skills.map(s => [s.name.toLowerCase(), s.id]));
    // Map from skill ID suffix (part after colon) to full skill ID
    const skillSuffixToId = new Map(skills.filter(s => s.id.includes(':')).map(s => [s.id.split(':').pop()!.toLowerCase(), s.id]));

    try {
        // Build dynamic system prompt with skills
        const systemPrompt = buildSkillAnalysisPrompt(skills);

        // Build prompt with context if available
        let prompt: string;
        if (contextMessages && contextMessages.length > 0) {
            const contextStr = contextMessages.map(m => `${m.role}: ${m.text}`).join('\n\n');
            prompt = `Previous conversation context:
${contextStr}

Current user message: "${userMessage}"

Analyze the current user message (considering the conversation context) and return the appropriate skills as JSON.`;
        } else {
            prompt = `User message: "${userMessage}"

Analyze this message and return the appropriate skills as JSON.`;
        }

        console.log('[SkillAnalysis] Sending request to AI model...');
        console.log('[SkillAnalysis] === SYSTEM PROMPT ===');
        console.log(systemPrompt);
        console.log('[SkillAnalysis] === USER PROMPT ===');
        console.log(prompt);
        console.log('[SkillAnalysis] === END PROMPTS ===');

        const result = await generateText({
            model: aiModel,
            instructions: systemPrompt,
            prompt,
            // A stalled tool-model endpoint must not hold the turn hostage.
            abortSignal: AbortSignal.timeout(25_000),
        });

        console.log('[SkillAnalysis] AI response received:', result.text);

        // Report selecting stage
        onProgress?.({
            stage: 'selecting',
            message: 'Selecting skills...',
        });

        // Parse the response
        const responseText = result.text.trim();
        let parsed: { skillIds?: string[]; reasoning?: string };

        try {
            // Try to extract JSON from the response
            const jsonMatch = responseText.match(/\{[\s\S]*\}/);
            if (jsonMatch) {
                parsed = JSON.parse(jsonMatch[0]);
            } else {
                parsed = JSON.parse(responseText);
            }
            console.log('[SkillAnalysis] Parsed response:', parsed);
        } catch {
            console.warn('[SkillAnalysis] Failed to parse skill analysis response:', responseText);
            return { skillIds: [], reasoning: 'Failed to parse response' };
        }

        // Validate and resolve skill IDs (with fuzzy matching support)
        const validSkillIds: string[] = [];
        for (const id of parsed.skillIds || []) {
            const idLower = id.toLowerCase();
            if (skillIdSet.has(id)) {
                // Exact match
                validSkillIds.push(id);
            } else if (skillSuffixToId.has(idLower)) {
                // Match by suffix (e.g., "algorithmic-art" -> "document-skills:algorithmic-art")
                validSkillIds.push(skillSuffixToId.get(idLower)!);
                console.log(`[SkillAnalysis] Resolved "${id}" to "${skillSuffixToId.get(idLower)}" via suffix match`);
            } else if (skillNameToId.has(idLower)) {
                // Match by name
                validSkillIds.push(skillNameToId.get(idLower)!);
                console.log(`[SkillAnalysis] Resolved "${id}" to "${skillNameToId.get(idLower)}" via name match`);
            } else {
                console.log(`[SkillAnalysis] Could not resolve skill ID: "${id}"`);
            }
        }
        console.log('[SkillAnalysis] Valid skill IDs after filtering:', validSkillIds);

        // Report ready stage with selected skills
        onProgress?.({
            stage: 'ready',
            message: validSkillIds.length > 0 ? `Selected ${validSkillIds.length} skill${validSkillIds.length > 1 ? 's' : ''}` : 'No skills needed',
            selectedSkills: validSkillIds,
        });

        return {
            skillIds: validSkillIds,
            reasoning: parsed.reasoning,
        };
    } catch (error) {
        console.error('Skill analysis failed:', error);
        onProgress?.({ stage: 'ready', message: 'Skill analysis failed', selectedSkills: [] });
        return { skillIds: [], reasoning: 'Analysis failed' };
    }
}

/**
 * Convert Skill objects to SkillInfo for analysis
 */
export function skillsToSkillInfo(skills: Skill[]): SkillInfo[] {
    return skills.map(skill => ({
        id: skill.id,
        name: skill.name,
        description: skill.description,
    }));
}
