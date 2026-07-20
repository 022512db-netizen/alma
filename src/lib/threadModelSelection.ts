interface ThreadModelSelectionSyncInput {
    activeThreadId?: string;
    selectionThreadId?: string;
    currentSelection?: string;
    incomingModel?: string;
    isAuthoritativeSnapshot: boolean;
    hasUserOverride: boolean;
}

/**
 * Decide whether a thread snapshot is allowed to hydrate the Composer model.
 *
 * SWR cache patches also change snapshot identity (for example when only
 * `isGenerating` changes). Those patches can still contain an older persisted
 * model and must never overwrite a model the user just picked in Composer.
 */
export function shouldSyncThreadModelSelection({
    activeThreadId,
    selectionThreadId,
    currentSelection,
    incomingModel,
    isAuthoritativeSnapshot,
    hasUserOverride,
}: ThreadModelSelectionSyncInput): boolean {
    if (!incomingModel) return false;
    if (selectionThreadId !== activeThreadId) return true;
    if (!currentSelection) return true;
    return isAuthoritativeSnapshot && !hasUserOverride;
}
