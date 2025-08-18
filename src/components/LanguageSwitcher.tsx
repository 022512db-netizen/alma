import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n } from '@/lib/useI18n';

export function LanguageSwitcher() {
    const { t, getCurrentLanguage, getSupportedLanguages, changeLanguage } = useI18n();

    const currentLanguage = getCurrentLanguage();
    const supportedLanguages = getSupportedLanguages();

    const handleLanguageChange = (value: string) => {
        changeLanguage(value);
    };

    return (
        <Select value={currentLanguage} onValueChange={handleLanguageChange}>
            <SelectTrigger className="w-32">
                <SelectValue placeholder={t('languageSwitcher.placeholder')} />
            </SelectTrigger>
            <SelectContent>
                {supportedLanguages.map(lang => (
                    <SelectItem key={lang.code} value={lang.code}>
                        {lang.name}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    );
}
