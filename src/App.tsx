import { HashRouter, Routes, Route } from 'react-router-dom';
import { SWRConfig } from 'swr';
import '@/App.css';
import { Main } from '@/pages/Main';
import { Chat } from '@/pages/Chat';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { QuickChat } from '@/pages/QuickChat';
import { Layout } from '@/components/Layout';
import { ChatLayout } from '@/components/ChatLayout';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { swrConfig } from '@/lib/swr-config';

export function App() {
    return (
        <SWRConfig value={swrConfig}>
            <ThemeProvider>
                <HashRouter>
                    <Routes>
                        <Route path="/settings" element={<SettingsWindow />} />
                        <Route path="/quick-chat" element={<QuickChat />} />
                        <Route
                            path="*"
                            element={
                                <Routes>
                                    <Route
                                        path="/"
                                        element={
                                            <Layout>
                                                <Main />
                                            </Layout>
                                        }
                                    />
                                    <Route
                                        path="/chat/:threadId"
                                        element={
                                            <ChatLayout>
                                                <Chat />
                                            </ChatLayout>
                                        }
                                    />
                                    <Route
                                        path="/chat"
                                        element={
                                            <ChatLayout>
                                                <Chat />
                                            </ChatLayout>
                                        }
                                    />
                                </Routes>
                            }
                        />
                    </Routes>
                </HashRouter>
            </ThemeProvider>
        </SWRConfig>
    );
}
