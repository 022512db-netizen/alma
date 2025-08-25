import { createContext, useContext, useEffect } from 'react';
import { useSettings } from '@/hooks/useSettings';

export type Theme = 'light' | 'dark' | 'system';

interface ThemeContextType {
    theme: Theme;
    effectiveTheme: 'light' | 'dark';
    setTheme: (theme: Theme) => void;
}

const ThemeContext = createContext<ThemeContextType | undefined>(undefined);

export function ThemeProvider({ children }: { children: React.ReactNode }) {
    const { settings, updateSettings } = useSettings();

    // Get current theme from settings, default to 'system'
    const theme = settings?.general?.theme ?? 'system';

    // Determine effective theme based on system preference when theme is 'system'
    const getEffectiveTheme = (currentTheme: Theme): 'light' | 'dark' => {
        if (currentTheme === 'system') {
            return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
        }
        return currentTheme;
    };

    const effectiveTheme = getEffectiveTheme(theme);

    const setTheme = async (newTheme: Theme) => {
        if (!settings) return;

        await updateSettings({
            general: {
                ...settings.general,
                theme: newTheme,
            },
        });
    };

    // Apply theme to document
    useEffect(() => {
        const root = document.documentElement;

        // Remove existing theme classes
        root.classList.remove('light', 'dark');

        // Add current effective theme class
        root.classList.add(effectiveTheme);
    }, [effectiveTheme]);

    // Listen for system theme changes when theme is set to 'system'
    useEffect(() => {
        if (theme !== 'system') return;

        const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
        const handleChange = () => {
            const newEffectiveTheme = getEffectiveTheme(theme);
            const root = document.documentElement;
            root.classList.remove('light', 'dark');
            root.classList.add(newEffectiveTheme);
        };

        mediaQuery.addEventListener('change', handleChange);
        return () => mediaQuery.removeEventListener('change', handleChange);
    }, [theme]);

    const value: ThemeContextType = {
        theme,
        effectiveTheme,
        setTheme,
    };

    return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme() {
    const context = useContext(ThemeContext);
    if (context === undefined) {
        throw new Error('useTheme must be used within a ThemeProvider');
    }
    return context;
}
