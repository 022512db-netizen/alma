import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import LanguageDetector from 'i18next-browser-languagedetector';

import en from '@/locales/en.json';
import zh from '@/locales/zh.json';
import ja from '@/locales/ja.json';

const resources = {
    en: {
        translation: en,
    },
    zh: {
        translation: zh,
    },
    ja: {
        translation: ja,
    },
};

i18n.use(LanguageDetector)
    .use(initReactI18next)
    .init({
        resources,
        fallbackLng: 'en',
        debug: false,

        interpolation: {
            escapeValue: false,
        },

        detection: {
            order: ['localStorage', 'navigator', 'htmlTag'],
            lookupLocalStorage: 'i18nextLng',
            caches: ['localStorage'],
        },
    });

// The BCP 47 tag the document should carry for an i18next language. Han
// characters are shared by Chinese and Japanese, so a bare `zh` still leaves
// the script ambiguous to the font fallback; name the region.
export function documentLangFor(language: string | undefined): string {
    const lng = (language ?? '').trim();
    if (!lng) return 'en';
    if (/^zh\b/i.test(lng)) return /^zh-(hant|tw|hk|mo)/i.test(lng) ? 'zh-TW' : 'zh-CN';
    if (/^ja\b/i.test(lng)) return 'ja';
    return lng;
}

// index.html says `lang="en"` forever, and the font fallback reads it: on
// Windows, Han text under an English lang is mapped glyph by glyph through
// the system's own fallback list, which mixes a Japanese face for the
// characters it has with a Chinese one for the rest — every input and
// message in mixed sizes (Discord report). Say which language the page is
// in, and the whole run takes one face.
if (typeof document !== 'undefined') {
    const sync = (language: string) => {
        document.documentElement.lang = documentLangFor(language);
    };
    sync(i18n.language);
    i18n.on('languageChanged', sync);
}

export default i18n;
