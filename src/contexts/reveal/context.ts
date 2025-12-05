import { createContext } from 'react';
import type { RevealContextValue } from './types';

export const RevealContext = createContext<RevealContextValue | null>(null);
