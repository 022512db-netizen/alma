import { AppSettings } from '@/types';
import { ReadAloudSettings } from './ReadAloudSettings';

interface TTSSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

/**
 * Text-to-Speech settings. Alma uses a single on-device voice engine
 * (sherpa-onnx) for both in-app "Read Aloud" and messaging-channel voice
 * replies (Discord / Telegram / WeChat / Feishu) — no provider/API key needed.
 */
export function TTSSettings({ settings, onUpdate }: TTSSettingsProps) {
    return (
        <div className="space-y-6">
            <div>
                <h3 className="text-lg font-medium">Text-to-Speech (TTS)</h3>
                <p className="text-sm text-muted-foreground">
                    A private, on-device voice — used for reading replies aloud in the app and for voice replies in your messaging channels.
                </p>
            </div>

            <ReadAloudSettings settings={settings} onUpdate={onUpdate} />
        </div>
    );
}
