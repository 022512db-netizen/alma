import { Button } from '@/components/ui/button';
import { useNavigate } from 'react-router-dom';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { useI18n } from '@/hooks';
import almaLogo from '@/../public/AppIcons/alma.png';

export function Main() {
    const { t } = useI18n();
    const navigate = useNavigate();

    const handleNewChat = async () => {
        try {
            const emptyThread = await chatThreadManager.focusEmptyChat();
            if (emptyThread) {
                navigate(`/chat/${emptyThread.id}`);
            }
        } catch (error) {
            console.error('Failed to create thread:', error);
        }
    };

    return (
        <div className="flex items-center justify-center h-full">
            <div className="text-center max-w-md mx-auto p-8">
                <img src={almaLogo} alt="Alma" className="w-24 h-24 mx-auto mb-4" />
                <h1 className="text-4xl font-bold mb-6 text-foreground" style={{ fontFamily: '"Slabo 27px", serif' }}>
                    Alma
                </h1>
                <p className="text-muted-foreground mb-8" style={{ fontFamily: '"Slabo 27px", serif' }}>
                    {t('app.description')}
                </p>
                <div className="space-y-4">
                    <Button size="lg" className="w-full" onClick={handleNewChat}>
                        {t('chat.newChat')}
                    </Button>
                    <div className="flex gap-2">
                        <Button
                            variant="outline"
                            className="flex-1"
                            onClick={() => {
                                if (window.settingsWindow) {
                                    // Open settings window and navigate to providers tab
                                    window.settingsWindow.open('providers').catch(console.error);
                                }
                            }}
                        >
                            {t('providers.configure') || 'Configure Providers'}
                        </Button>
                        <Button
                            variant="outline"
                            className="flex-1"
                            onClick={() => {
                                if (window.settingsWindow) {
                                    window.settingsWindow.open().catch(console.error);
                                }
                            }}
                        >
                            {t('settings.title')}
                        </Button>
                    </div>
                </div>
                <div className="mt-8 text-xs text-gray-500">
                    <p>{t('main.configureProvider') || 'Please configure at least one AI Provider to start chatting'}</p>
                </div>
            </div>
        </div>
    );
}
