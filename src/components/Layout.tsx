import * as React from 'react';
import { TitleBar } from '@/components/TitleBar';
import { Sidebar } from '@/components/Sidebar';
import { WindowControls } from '@/components/WindowControls';

interface LayoutProps {
    children: React.ReactNode;
}

export function Layout({ children }: LayoutProps) {
    const [sidebarCollapsed, setSidebarCollapsed] = React.useState(false);
    const [sidebarWidth, setSidebarWidth] = React.useState(256);

    return (
        <div className="h-screen bg-slate-100 dark:bg-slate-900 flex relative">
            {/* Sidebar 固定定位，不占据布局空间 */}
            <div className="absolute left-0 top-0 h-screen z-10" style={{ width: sidebarWidth }}>
                <Sidebar
                    collapsed={sidebarCollapsed}
                    onToggle={() => setSidebarCollapsed(!sidebarCollapsed)}
                    width={sidebarWidth}
                    onWidthChange={setSidebarWidth}
                    minWidth={200}
                    maxWidth={500}
                />
            </div>

            {/* 右侧区域：上方是 titlebar（不含控制按钮），下方是内容 */}
            <div className="flex-1 flex flex-col transition-all duration-500 ease-in-out" style={{ marginLeft: sidebarCollapsed ? 0 : sidebarWidth + 6 }}>
                <TitleBar />
                <div className="flex-1 p-4 overflow-auto">{children}</div>
            </div>

            {/* Window controls 固定在左上角，最高层级 */}
            <div className="fixed top-1 left-2 h-12 flex items-center px-3 z-[100] pointer-events-none">
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <WindowControls onSidebarToggle={() => setSidebarCollapsed(!sidebarCollapsed)} />
                </div>
            </div>
        </div>
    );
}
