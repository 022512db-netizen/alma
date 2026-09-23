import i18n from '@/lib/i18n';
import { inlineTranslationCore, type InlineTranslationCore } from './core';

export { INLINE_TRANSLATION_ATTR, inlineTranslationCore } from './core';
export type { InlineTranslationCore, InlineTranslationPrepared } from './core';
export { detectScriptFamily, shouldOfferTranslation, targetLanguageName, uiScriptFamily } from './language';

/** Class the renderer's own translation spans carry; styled in index.css. */
export const INLINE_TRANSLATION_CLASS = 'alma-inline-translation';

/**
 * The language selections are translated into (settings general.translateTo).
 * Unset means the UI language, so an English UI never offers to translate
 * English (Discord #chit-chat-cn: Tom, who reads an English UI and wanted
 * English passages in Chinese).
 */
let preferredTarget: string | undefined;

export function setPreferredTranslationTarget(language: string | undefined): void {
    preferredTarget = language && language !== 'auto' ? language : undefined;
}

export function translationTargetLanguage(): string {
    return preferredTarget ?? i18n.language;
}

let host: InlineTranslationCore | null = null;

/**
 * The one translator for the renderer's own document (chat messages, file
 * previews). Created on first use, and from then on a click anywhere on a
 * translation span reverts it.
 */
export function getHostTranslator(): InlineTranslationCore {
    if (!host) {
        host = inlineTranslationCore(document, { markClass: INLINE_TRANSLATION_CLASS, revertTitle: i18n.t('translate.clickToRevert') });
        host.bindRevertOnClick();
    }
    return host;
}

/**
 * Inline style for translation spans in the embedded browser's guest page,
 * which has none of our stylesheets. Same look as the host class: a quiet
 * dashed underline saying "this is a translation, click to undo".
 */
export const GUEST_MARK_STYLE =
    'text-decoration: underline dashed; text-decoration-color: color-mix(in srgb, currentColor 35%, transparent); text-underline-offset: 3px; text-decoration-thickness: 1px; cursor: pointer;';

/** Source of a guest-side translator, evaluated once per guest document. */
export function guestTranslatorScript(): string {
    const opts = JSON.stringify({ markStyle: GUEST_MARK_STYLE, revertTitle: i18n.t('translate.clickToRevert') });
    return `(() => {
        if (!window.__almaTranslator) {
            window.__almaTranslator = (${String(inlineTranslationCore)})(document, ${opts});
            window.__almaTranslator.bindRevertOnClick();
        }
        return window.__almaTranslator;
    })()`;
}
