// First launch on the phone when it's set to drive a Mac but has none yet.
// One job: get the camera on the QR code. Pasting and phone-only are
// quieter routes underneath.

import { QrCode } from 'lucide-react';
import { useI18n } from '@/hooks';
import almaLogo from '@/../public/AppIcons/alma.png';
import { usePairingActions } from './PhoneConnectionScreen';
import './phoneI18n';

interface PhoneOnboardingProps {
    onUsePhoneOnly: () => void;
}

export function PhoneOnboarding({ onUsePhoneOnly }: PhoneOnboardingProps) {
    const { t } = useI18n();
    const { scan, paste, busy, notice, scanner } = usePairingActions();

    return (
        <div className="flex h-full w-full flex-col bg-background text-foreground">
            <div className="flex flex-1 flex-col items-center justify-center px-8 text-center">
                <img src={almaLogo} alt="" className="mb-8 h-[88px] w-[88px] rounded-[22px]" draggable={false} />
                <h1 className="text-[30px] font-bold leading-tight tracking-tight">{t('phone.onboarding.title', 'Connect to your Mac')}</h1>
                <p className="mt-3 max-w-[320px] text-[16px] leading-6 text-muted-foreground">
                    {t('phone.onboarding.subtitle', 'Alma runs on your desktop. Pair this iPhone once and it follows you anywhere.')}
                </p>
            </div>

            <div className="flex flex-col items-stretch gap-3 px-6" style={{ paddingBottom: 'calc(env(safe-area-inset-bottom) + 24px)' }}>
                <p className="mb-1 min-h-5 text-center text-[13px] leading-5 text-muted-foreground">
                    {notice ?? t('phone.onboarding.step', 'On your Mac: Alma → Settings → Remote Access')}
                </p>
                <button
                    type="button"
                    onClick={scan}
                    disabled={busy}
                    className="flex h-[54px] items-center justify-center gap-2.5 rounded-[16px] bg-primary text-[17px] font-semibold text-primary-foreground active:opacity-80 disabled:opacity-50"
                >
                    <QrCode size={22} />
                    {t('phone.onboarding.scan', 'Scan QR code')}
                </button>
                <button
                    type="button"
                    onClick={() => void paste()}
                    disabled={busy}
                    className="flex h-[54px] items-center justify-center rounded-[16px] bg-muted text-[17px] font-medium text-foreground active:opacity-80 disabled:opacity-50"
                >
                    {t('phone.onboarding.paste', 'Paste link instead')}
                </button>
                <button type="button" onClick={onUsePhoneOnly} className="mt-1 h-11 text-[15px] text-muted-foreground active:opacity-60">
                    {t('phone.onboarding.phoneOnly', 'Use this iPhone only')}
                </button>
            </div>
            {scanner}
        </div>
    );
}
