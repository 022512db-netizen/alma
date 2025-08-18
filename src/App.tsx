import { HashRouter, Routes, Route } from 'react-router-dom';
import '@/App.css';
import { Main } from '@/pages/Main';
import { Chat } from '@/pages/Chat';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { Layout } from '@/components/Layout';
import { ChatLayout } from '@/components/ChatLayout';
import { SettingsProvider } from '@/components/SettingsProvider';
import { ProviderProvider } from '@/components/ProviderProvider';

export function App() {
    return (
        <SettingsProvider>
            <ProviderProvider>
                <HashRouter>
                    <Routes>
                        <Route path="/settings" element={<SettingsWindow />} />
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
            </ProviderProvider>
        </SettingsProvider>
    );
}
