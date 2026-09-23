import { useCallback, useState } from 'react';
import { toast } from 'sonner';
import i18n from '@/lib/i18n';
import { referencesApiClient } from '@/services';
import {
    INLINE_TRANSLATION_ATTR,
    getHostTranslator,
    shouldOfferTranslation,
    targetLanguageName,
    translationTargetLanguage,
    type InlineTranslationCore,
} from '@/lib/inlineTranslation';

/**
 * Translate a selection in place, on the renderer's own document or on a
 * translator handed in (the embedded browser's guest). The selection is
 * staged first so a re-render between the request and the reply cannot put
 * the translation somewhere else — `apply` refuses when the nodes moved.
 */
export function useInlineTranslate() {
    const [busy, setBusy] = useState(false);

    const translateRange = useCallback(async (range: Range, translator: InlineTranslationCore = getHostTranslator()): Promise<boolean> => {
        const prepared = translator.prepare(range);
        if (!prepared) return false;
        setBusy(true);
        try {
            const translations = await referencesApiClient.translateSegments(prepared.segments, targetLanguageName(translationTargetLanguage()));
            const applied = translator.apply(prepared.jobId, translations);
            if (!applied) translator.cancel(prepared.jobId);
            return applied;
        } catch (err) {
            translator.cancel(prepared.jobId);
            toast.error(err instanceof Error && err.message ? err.message : i18n.t('translate.failed'));
            return false;
        } finally {
            setBusy(false);
        }
    }, []);

    return { busy, translateRange };
}

/**
 * Whether a "translate" action belongs next to this selection at all: the
 * text reads in another script than the translation target, and it is not
 * already a translation.
 */
export function offersTranslation(text: string, range?: Range | null): boolean {
    if (range) {
        const node = range.commonAncestorContainer;
        const el = node instanceof Element ? node : node.parentElement;
        if (el?.closest(`[${INLINE_TRANSLATION_ATTR}]`)) return false;
    }
    return shouldOfferTranslation(text, translationTargetLanguage());
}
