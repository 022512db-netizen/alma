import { useContext } from 'react';
import { RevealContext } from './context';

export function useReveal() {
    const context = useContext(RevealContext);
    if (!context) {
        throw new Error('useReveal must be used within a RevealProvider');
    }
    return context;
}
