import { resolveModelCapabilities } from '../resolve-model-capabilities';
import { parseModelString } from '../model-utils';

type VisionCapabilityResolver = (providerId: string, modelId: string) => Promise<{ vision?: boolean }>;

/**
 * Resolve the image-input capability for the model that will actually execute a
 * sub-agent. A Task may select a different model from its parent, so blindly
 * inheriting the parent's value is wrong; when it keeps the parent model,
 * however, the already-resolved parent value is the safest fallback.
 */
export async function resolveSubagentVisionInput(
    executionModelString: string | null,
    inheritedVisionInput: boolean | undefined,
    resolver: VisionCapabilityResolver = resolveModelCapabilities
): Promise<boolean | undefined> {
    if (!executionModelString) return inheritedVisionInput;

    const parsed = parseModelString(executionModelString);
    if (!parsed) return inheritedVisionInput;

    try {
        const capabilities = await resolver(parsed.providerId, parsed.modelId);
        return capabilities.vision;
    } catch (error) {
        console.warn(
            `[Agent] Failed to resolve vision capability for ${executionModelString}; inheriting the parent capability:`,
            error instanceof Error ? error.message : error
        );
        return inheritedVisionInput;
    }
}
