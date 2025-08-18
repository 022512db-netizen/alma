import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { settingsManager } from './settings';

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

// Listen for settings changes to update language
if (typeof window !== 'undefined') {
    settingsManager.addListener(settings => {
        if (settings.general.language !== i18n.language) {
            i18n.changeLanguage(settings.general.language);
        }
    });
}

export default i18n;
