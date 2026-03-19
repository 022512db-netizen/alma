import openclawImg from '@/assets/openclaw.png';

export function OpenClawIcon({ size = 18 }: { size?: number }) {
    return <img src={openclawImg} alt="OpenClaw" width={size} height={size} style={{ objectFit: 'contain', filter: 'grayscale(1)' }} />;
}
