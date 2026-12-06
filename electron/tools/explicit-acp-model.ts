import { parseModelString } from '../model-utils';

type ACPProviderLike = { type: string; enabled: boolean };

/**
 * The task's explicit model when it is on an enabled ACP provider. Such an
 * agent runs its own loop, so it takes the whole task rather than serving
 * as the built-in subagent's model (Discord: tangcuyu).
 */
export function explicitACPModel<P extends ACPProviderLike>(
    model: string | null | undefined,
    lookup: (providerId: string) => P | null | undefined
): { provider: P; modelId: string } | null {
    const raw = model?.trim();
    const parsed = raw ? parseModelString(raw) : null;
    if (!parsed) return null;
    const provider = lookup(parsed.providerId);
    if (!provider || provider.type !== 'acp' || !provider.enabled) return null;
    return { provider, modelId: parsed.modelId };
}
