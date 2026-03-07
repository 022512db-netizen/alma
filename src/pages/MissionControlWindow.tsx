import { useCallback } from 'react';
import { Rocket, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { WindowControls } from '@/components/WindowControls';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { MissionControlDashboard } from '@/components/MissionControl/MissionControlDashboard';

const HEADER_HEIGHT = 53;

export function MissionControlWindow() {
    const { isMac } = usePlatformContext();

    const handleCloseWindow = useCallback(() => {
        if (window.missionControlWindow?.close) {
            window.missionControlWindow.close();
        } else {
            window.close();
        }
    }, []);

    return (
        <div className={`min-h-screen relative ${isMac ? 'rounded-[26px] overflow-hidden' : ''}`} style={{ backgroundColor: '#0a0e17' }}>
            {/* Background */}
            <div className={`absolute inset-0 ${isMac ? 'rounded-[26px]' : ''}`} style={{ backgroundColor: '#0a0e17' }} />

            {/* Subtle grid overlay */}
            <div
                className={`absolute inset-0 opacity-[0.03] ${isMac ? 'rounded-[26px]' : ''}`}
                style={{
                    backgroundImage:
                        'linear-gradient(rgba(6,182,212,0.3) 1px, transparent 1px), linear-gradient(90deg, rgba(6,182,212,0.3) 1px, transparent 1px)',
                    backgroundSize: '40px 40px',
                }}
            />

            {/* Header */}
            <div
                className="fixed top-0 left-0 right-0 z-20 flex items-center justify-between px-6 border-b border-white/[0.06]"
                style={
                    {
                        height: HEADER_HEIGHT,
                        backgroundColor: 'rgba(10, 14, 23, 0.85)',
                        backdropFilter: 'blur(12px)',
                        WebkitAppRegion: 'drag',
                    } as React.CSSProperties
                }
            >
                <div className="flex items-center gap-2.5">
                    <Rocket className="w-4 h-4 text-cyan-400" />
                    <h1 className="text-sm font-semibold text-slate-200 tracking-wide">Mission Control</h1>
                </div>
                <div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {isMac ? (
                        <Button variant="ghost" size="icon" onClick={handleCloseWindow} className="text-slate-500 hover:text-slate-300 hover:bg-white/[0.06]">
                            <X className="w-4 h-4" />
                        </Button>
                    ) : (
                        <WindowControls />
                    )}
                </div>
            </div>

            {/* Content */}
            <div className="relative z-10" style={{ paddingTop: HEADER_HEIGHT, height: '100vh' }}>
                <MissionControlDashboard />
            </div>
        </div>
    );
}
