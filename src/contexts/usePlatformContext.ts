import { useContext } from 'react';
import { PlatformContext, PlatformContextValue } from './platformContextDef';

export function usePlatformContext(): PlatformContextValue {
    const context = useContext(PlatformContext);
    if (!context) {
        throw new Error('usePlatformContext must be used within a PlatformProvider');
    }
    return context;
}
