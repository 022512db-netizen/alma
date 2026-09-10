export interface PresentationToolProgress {
    presentationId: string;
    outputPath: string;
    revision: number;
    slideId: string;
    slideCount: number;
}

function objectOutput(output: unknown): Record<string, unknown> | null {
    if (output && typeof output === 'object' && !Array.isArray(output)) return output as Record<string, unknown>;
    if (typeof output !== 'string') return null;
    try {
        const parsed = JSON.parse(output) as unknown;
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : null;
    } catch {
        return null;
    }
}

export function getPresentationToolProgress(toolName: string, state: string, output: unknown): PresentationToolProgress | null {
    if (toolName !== 'PresentationUpsertSlide' || state !== 'output-available') return null;
    const value = objectOutput(output);
    if (!value) return null;
    const presentationId = value.presentation_id;
    const outputPath = value.output_path;
    const revision = value.revision;
    const slideId = value.slide_id;
    const slideCount = value.slide_count;
    if (
        typeof presentationId !== 'string' ||
        typeof outputPath !== 'string' ||
        !outputPath.toLowerCase().endsWith('.pptx') ||
        typeof revision !== 'number' ||
        typeof slideId !== 'string' ||
        typeof slideCount !== 'number'
    ) {
        return null;
    }
    return { presentationId, outputPath, revision, slideId, slideCount };
}
