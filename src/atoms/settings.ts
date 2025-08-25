import { AppSettings } from '@/types';
import { atom } from 'jotai';

export const settingsAtom = atom<AppSettings | undefined>(undefined);
