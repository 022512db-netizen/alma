/**
 * Which writing system a passage is mostly in, and whether it is one the
 * app's own language already reads. Selected text only gets a "translate"
 * action when its script differs from the UI language's: Chinese under a
 * Chinese UI is left alone, English under it is offered (Discord report).
 *
 * Script, not language: the renderer has no language model of its own, and
 * telling French from English is not worth one. Latin text under an English
 * UI is treated as already readable.
 */
export type ScriptFamily = 'han' | 'ja' | 'ko' | 'latin' | 'cyrillic' | 'arabic' | 'thai' | 'hebrew' | 'greek' | 'devanagari' | 'none';

const RANGES: Array<[ScriptFamily | 'kana', RegExp]> = [
    ['kana', /[぀-ヿㇰ-ㇿｦ-ﾟ]/],
    ['han', /[㐀-䶿一-鿿豈-﫿]/],
    ['ko', /[ᄀ-ᇿ㄰-㆏가-힯]/],
    ['latin', /[A-Za-zÀ-ɏ]/],
    ['cyrillic', /[Ѐ-ӿ]/],
    ['arabic', /[؀-ۿݐ-ݿ]/],
    ['thai', /[฀-๿]/],
    ['hebrew', /[֐-׿]/],
    ['greek', /[Ͱ-Ͽ]/],
    ['devanagari', /[ऀ-ॿ]/],
];

/** At least this much letter weight before a guess is worth acting on. */
const MIN_LETTERS = 2;

/** A CJK character carries about a word's worth of text; a Latin letter, a fraction of one. */
const WEIGHT: Partial<Record<ScriptFamily | 'kana', number>> = { han: 2.5, kana: 2.5, ko: 2.5 };

export function detectScriptFamily(text: string): ScriptFamily {
    const counts = new Map<string, number>();
    let letters = 0;
    for (const ch of text) {
        for (const [family, re] of RANGES) {
            if (re.test(ch)) {
                const w = WEIGHT[family] ?? 1;
                counts.set(family, (counts.get(family) ?? 0) + w);
                letters += w;
                break;
            }
        }
    }
    if (letters < MIN_LETTERS) return 'none';
    const kana = counts.get('kana') ?? 0;
    const han = counts.get('han') ?? 0;
    // Japanese prose always carries kana; Chinese never does.
    if (kana > 0 && kana + han >= letters / 2) return 'ja';
    let best: ScriptFamily = 'none';
    let bestCount = 0;
    for (const [family, count] of counts) {
        if (family === 'kana') continue;
        if (count > bestCount) {
            best = family as ScriptFamily;
            bestCount = count;
        }
    }
    return bestCount * 2 >= letters ? best : 'none';
}

/** The script the UI language is written in. */
export function uiScriptFamily(language: string | undefined): ScriptFamily {
    const lng = (language ?? '').toLowerCase();
    if (lng.startsWith('zh')) return 'han';
    if (lng.startsWith('ja')) return 'ja';
    if (lng.startsWith('ko')) return 'ko';
    if (/^(ru|uk|bg|sr|be|mk|kk)\b/.test(lng)) return 'cyrillic';
    if (/^(ar|fa|ur)\b/.test(lng)) return 'arabic';
    if (lng.startsWith('th')) return 'thai';
    if (lng.startsWith('he')) return 'hebrew';
    if (lng.startsWith('el')) return 'greek';
    if (/^(hi|mr|ne)\b/.test(lng)) return 'devanagari';
    return 'latin';
}

/** True when the passage reads as a different script from the UI language's. */
export function shouldOfferTranslation(text: string, uiLanguage: string | undefined): boolean {
    const family = detectScriptFamily(text);
    return family !== 'none' && family !== uiScriptFamily(uiLanguage);
}

/** The name the model is asked to translate into, from the i18next language tag. */
export function targetLanguageName(language: string | undefined): string {
    const lng = (language ?? 'en').toLowerCase();
    if (/^zh-(hant|tw|hk|mo)/.test(lng)) return 'Traditional Chinese';
    if (lng.startsWith('zh')) return 'Simplified Chinese';
    if (lng.startsWith('ja')) return 'Japanese';
    if (lng.startsWith('ko')) return 'Korean';
    const names: Record<string, string> = {
        en: 'English',
        fr: 'French',
        de: 'German',
        es: 'Spanish',
        pt: 'Portuguese',
        it: 'Italian',
        ru: 'Russian',
        ar: 'Arabic',
        th: 'Thai',
        vi: 'Vietnamese',
        id: 'Indonesian',
        tr: 'Turkish',
        pl: 'Polish',
        nl: 'Dutch',
        hi: 'Hindi',
        he: 'Hebrew',
        el: 'Greek',
        uk: 'Ukrainian',
    };
    return names[lng.split('-')[0]] ?? 'English';
}
