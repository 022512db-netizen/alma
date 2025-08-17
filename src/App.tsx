import { BrowserRouter, Routes, Route } from 'react-router-dom';
import '@/App.css';
import { Main } from '@/pages/Main';
import { Layout } from '@/components/Layout';

export function App() {
    return (
        <BrowserRouter>
            <Layout>
                <Routes>
                    <Route path="/" element={<Main />} />
                    <Route path="/about" element={<h1>About</h1>} />
                </Routes>
            </Layout>
        </BrowserRouter>
    );
}
