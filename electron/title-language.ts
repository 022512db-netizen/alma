/**
 * The language of a conversation's user messages, as far as its script
 * tells: Chinese, Japanese or Korean, or '' when it says nothing (Latin
 * text, fewer than two CJK characters). The title prompt names it, since a
 * small tool model handed a Chinese chat and the instruction "the same
 * language as the user's message" still answered in Japanese, both written
 * in kanji (Discord: Lifesign). Mirrors server-go/internal/threadshttp
 * titleLanguage.
 */
export function titleLanguage(texts: string[]): string {
    let han = 0;
    let kana = 0;
    let hangul = 0;
    for (const text of texts) {
        for (const ch of text) {
            const c = ch.codePointAt(0)!;
            if ((c >= 0x4e00 && c <= 0x9fff) || (c >= 0x3400 && c <= 0x4dbf) || (c >= 0xf900 && c <= 0xfaff) || (c >= 0x20000 && c <= 0x2ffff)) han++;
            else if ((c >= 0x3040 && c <= 0x30ff && c !== 0x30fb) || (c >= 0x31f0 && c <= 0x31ff) || (c >= 0xff66 && c <= 0xff9f)) kana++;
            else if ((c >= 0xac00 && c <= 0xd7af) || (c >= 0x1100 && c <= 0x11ff) || (c >= 0x3130 && c <= 0x318f)) hangul++;
        }
    }
    if (han + kana + hangul < 2) return '';
    if (hangul > han + kana) return 'Korean';
    // Japanese prose is rarely under a tenth kana; Chinese has none.
    if (kana > 0 && kana * 10 >= han + kana) return 'Japanese';
    if (han > 0) return 'Chinese';
    return '';
}

/** The line the title prompt ends with for titleLanguage's answer ('' for none). */
export function titleLanguageHint(texts: string[]): string {
    const lang = titleLanguage(texts);
    return lang ? `\n\nThe user writes in ${lang}: write the title in ${lang}.` : '';
}
