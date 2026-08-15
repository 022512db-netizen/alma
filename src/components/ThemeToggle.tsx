import { Moon, Sun, LaptopMinimal } from 'lucide-react';
import i18n from '@/lib/i18n';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { useI18n, useTheme } from '@/hooks';

export function ThemeToggle() {
    const { theme, effectiveTheme, setTheme } = useTheme();
    const { t } = useI18n();

    const handleToggle = () => {
        // Cycle through themes: light -> dark -> system
        switch (theme) {
            case 'light':
                setTheme('dark');
                break;
            case 'dark':
                setTheme('system');
                break;
            case 'system':
                setTheme('light');
                break;
        }
    };

    const getIcon = () => {
        if (theme === 'system') {
            return <LaptopMinimal className="h-4 w-4" />;
        }
        return effectiveTheme === 'dark' ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />;
    };

    const getTooltipText = () => {
        switch (theme) {
            case 'light':
                return t('settings.appearance.light');
            case 'dark':
                return t('settings.appearance.dark');
            case 'system':
                return t('settings.appearance.system');
        }
    };

    return (
        <TooltipProvider>
            <Tooltip>
                <TooltipTrigger asChild>
                    <Button variant="ghost" size="icon" onClick={handleToggle} className="relative h-9 w-9">
                        {getIcon()}
                        <span className="sr-only">{i18n.t('common.toggleTheme')}</span>
                    </Button>
                </TooltipTrigger>
                <TooltipContent>
                    <p>{getTooltipText()}</p>
                </TooltipContent>
            </Tooltip>
        </TooltipProvider>
    );
}
