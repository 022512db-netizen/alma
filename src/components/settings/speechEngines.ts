import i18n from '@/lib/i18n';
import type { SpeechEngineId } from '@/services/ttsSpeechApiClient';

const NAMES: Record<Exclude<SpeechEngineId, 'sherpa'>, string> = {
    cosyvoice2: 'CosyVoice 2',
    cosyvoice3: 'CosyVoice 3',
    qwen3: 'Qwen3-TTS',
};

export function engineLabel(id: SpeechEngineId): string {
    return id === 'sherpa' ? i18n.t('settings.readAloud.engineStandard') : NAMES[id];
}
