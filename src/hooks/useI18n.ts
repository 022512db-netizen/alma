import { useTranslation } from 'react-i18next';

export const useI18n = () => {
    const { t, i18n } = useTranslation();

    const changeLanguage = (lng: string) => {
        i18n.changeLanguage(lng);
    };

    const getCurrentLanguage = () => {
        return i18n.language;
    };

    const getSupportedLanguages = () => {
        return [
            { code: 'en', name: 'English' },
            { code: 'zh', name: '中文' },
            { code: 'ja', name: '日本語' },
        ];
    };

    return {
        t,
        changeLanguage,
        getCurrentLanguage,
        getSupportedLanguages,
    };
};
