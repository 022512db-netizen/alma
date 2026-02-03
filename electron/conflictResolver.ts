import { generateText } from 'ai';
import { getEffectiveToolModel } from './tool-model';
import { parseModelString } from './model-utils';
import { getAIModelByProviderId } from './ai-model';
import type { ConflictedFile } from './gitService';

export interface ConflictResolutionResult {
    filePath: string;
    resolvedContent: string;
    explanation: string;
    confidence: 'high' | 'medium' | 'low';
}

export interface ConflictContext {
    prTitle?: string;
    prDescription?: string;
    branchName?: string;
    targetBranch?: string;
}

/**
 * Resolve a single conflict file using AI
 */
export async function resolveConflictWithAI(conflictedFile: ConflictedFile, context?: ConflictContext): Promise<ConflictResolutionResult> {
    // Get tool model
    const toolModelResult = await getEffectiveToolModel();
    if (!toolModelResult.model) {
        throw new Error('No tool model configured. Please configure a model in settings.');
    }

    const parsedToolModel = parseModelString(toolModelResult.model);
    if (!parsedToolModel) {
        throw new Error('Invalid tool model format');
    }

    const { providerId, modelId } = parsedToolModel;

    // Get AI model
    const aiModel = await getAIModelByProviderId(providerId, modelId);
    if (!aiModel) {
        throw new Error('Tool model provider not found, disabled, or not authenticated');
    }

    // Prepare context information
    const contextInfo = context
        ? `
Context:
- Branch: ${context.branchName || 'unknown'}
- Target: ${context.targetBranch || 'main'}
${context.prTitle ? `- PR Title: ${context.prTitle}` : ''}
${context.prDescription ? `- PR Description: ${context.prDescription}` : ''}
`
        : '';

    // Truncate content if too long to avoid token limits
    const maxContentLength = 4000;
    const truncate = (content: string) => (content.length > maxContentLength ? content.substring(0, maxContentLength) + '\n... (content truncated)' : content);

    const systemPrompt = `You are an expert software engineer helping to resolve git merge conflicts.

Your task is to analyze the conflict and produce a resolved version that:
1. Preserves the intent of both changes when possible
2. Makes logical sense in the context of the codebase
3. Maintains code correctness and consistency
4. Follows the existing code style

IMPORTANT:
- Output ONLY the resolved file content, nothing else
- Do NOT include conflict markers (<<<<<<, ======, >>>>>>)
- Do NOT include any explanation in the output
- The output should be the exact content that should be written to the file

After the resolved content, on a new line starting with "---EXPLANATION---", provide:
1. A brief explanation of how you resolved the conflict
2. Your confidence level: HIGH (obvious resolution), MEDIUM (reasonable but review recommended), LOW (complex conflict, careful review needed)

Format:
[resolved file content here]
---EXPLANATION---
[your explanation]
CONFIDENCE: [HIGH|MEDIUM|LOW]`;

    const userPrompt = `Resolve this merge conflict in file: ${conflictedFile.path}

${contextInfo}

=== OURS VERSION (current branch) ===
${truncate(conflictedFile.oursContent)}

=== THEIRS VERSION (incoming changes) ===
${truncate(conflictedFile.theirsContent)}

${conflictedFile.baseContent ? `=== BASE VERSION (common ancestor) ===\n${truncate(conflictedFile.baseContent)}` : ''}

=== FILE WITH CONFLICT MARKERS ===
${truncate(conflictedFile.conflictMarkers)}

Please resolve this conflict and output the complete resolved file content.`;

    const result = await generateText({
        model: aiModel,
        messages: [
            { role: 'system', content: systemPrompt },
            { role: 'user', content: userPrompt },
        ],
        maxOutputTokens: 8000,
    });

    // Parse the response
    const responseText = result.text;
    const explanationSeparator = '---EXPLANATION---';
    const separatorIndex = responseText.indexOf(explanationSeparator);

    let resolvedContent: string;
    let explanation = 'AI resolved the conflict';
    let confidence: 'high' | 'medium' | 'low' = 'medium';

    if (separatorIndex !== -1) {
        resolvedContent = responseText.substring(0, separatorIndex).trim();
        const explanationPart = responseText.substring(separatorIndex + explanationSeparator.length).trim();

        // Extract confidence level
        const confidenceMatch = explanationPart.match(/CONFIDENCE:\s*(HIGH|MEDIUM|LOW)/i);
        if (confidenceMatch) {
            confidence = confidenceMatch[1].toLowerCase() as 'high' | 'medium' | 'low';
            explanation = explanationPart.replace(/CONFIDENCE:\s*(HIGH|MEDIUM|LOW)/i, '').trim();
        } else {
            explanation = explanationPart;
        }
    } else {
        resolvedContent = responseText.trim();
    }

    return {
        filePath: conflictedFile.path,
        resolvedContent,
        explanation,
        confidence,
    };
}

/**
 * Resolve all conflict files using AI
 */
export async function resolveAllConflictsWithAI(
    conflictedFiles: ConflictedFile[],
    context?: ConflictContext,
    onProgress?: (current: number, total: number, file: string) => void
): Promise<ConflictResolutionResult[]> {
    const results: ConflictResolutionResult[] = [];
    const total = conflictedFiles.length;

    for (let i = 0; i < conflictedFiles.length; i++) {
        const file = conflictedFiles[i];

        if (onProgress) {
            onProgress(i + 1, total, file.path);
        }

        try {
            const result = await resolveConflictWithAI(file, context);
            results.push(result);
        } catch (error) {
            console.error(`[ConflictResolver] Failed to resolve conflict in ${file.path}:`, error);
            // Add a failed result so the caller knows which files couldn't be resolved
            results.push({
                filePath: file.path,
                resolvedContent: file.conflictMarkers, // Keep the conflict markers
                explanation: `Failed to resolve: ${error instanceof Error ? error.message : 'Unknown error'}`,
                confidence: 'low',
            });
        }
    }

    return results;
}
