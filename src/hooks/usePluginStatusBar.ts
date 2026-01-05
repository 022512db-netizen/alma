import { useState, useEffect } from 'react';

export interface StatusBarItemState {
    id: string;
    pluginId: string;
    text: string;
    tooltip?: string;
    command?: string;
    alignment: 'left' | 'right';
    priority: number;
    visible: boolean;
}

export function usePluginStatusBar() {
    const [items, setItems] = useState<StatusBarItemState[]>([]);

    useEffect(() => {
        if (!window.pluginStatusBar) {
            return;
        }

        // Fetch initial state on mount
        window.pluginStatusBar.getState().then(event => {
            setItems(event.items);
        });

        // Subscribe to updates
        const unsubscribe = window.pluginStatusBar.onUpdate(event => {
            setItems(event.items);
        });

        return () => {
            unsubscribe();
        };
    }, []);

    const leftItems = items.filter(item => item.alignment === 'left');
    const rightItems = items.filter(item => item.alignment === 'right');

    return {
        items,
        leftItems,
        rightItems,
        hasItems: items.length > 0,
    };
}
