# Postmortem: 任务控制面板界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-094 |
| **严重级别** | P2 - 中等 (功能不可用) |
| **影响范围** | 所有使用任务控制面板的用户，无法正确查看任务状态和进度 |
| **发生时间** | 2026-03-08 01:14:41 ~ 2026-03-08 02:59:08 +0800 |
| **持续时间** | 约 1 小时 45 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

任务控制面板（Mission Control）存在多个关键功能故障，导致用户无法正常使用该功能：

1. **任务状态显示错误**：任务目标状态显示为 0/N，无法正确识别 'done' 和 'in-progress' 状态
2. **API 连接错误**：在 Electron 开发模式下，面板错误地将 Vite 服务器（localhost:5173）识别为 API 服务器，导致无法获取真实数据
3. **自动刷新失效**：在 Electron 窗口环境中，自动发现 API URL 机制失效，面板无法自动连接到后端服务

这些问题导致任务控制面板完全无法正常工作，用户看到空白或错误的数据，影响了项目管理和任务跟踪功能。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 01:14 | 修复自动刷新和 baseURL 回退机制 | `db0d511` |
| 03-08 02:15 | 移除错误的 window.location API 回退 | `70f19d8` |
| 03-08 02:59 | **主要修复**：修复任务状态识别和自动任务创建 | `e490b83` |

## 根因分析

### 问题 1: 任务状态映射不一致

**文件**: `src/components/MissionControl/MissionCard.tsx`, `src/components/MissionControl/MissionDetail.tsx`

**问题**：MissionExecutor 在后端写入任务目标状态时使用 'done'/'in-progress'，但前端 UI 组件只识别 'completed'/'active' 状态，导致状态映射失效。

```typescript
// 问题代码 - UI 只识别特定状态值
// 前端期望的状态：'completed'/'active'
// 后端实际写入：'done'/'in-progress'
const completedGoals = goals.filter(g => g.status === 'completed').length;
const activeGoals = goals.filter(g => g.status === 'active').length;
```

**修复**：统一状态识别，使 UI 能够正确识别后端写入的状态值。

```typescript
// 修复代码 - 支持后端实际使用的状态值
const completedGoals = goals.filter(g => g.status === 'done' || g.status === 'completed').length;
const activeGoals = goals.filter(g => g.status === 'in-progress' || g.status === 'active').length;
```

### 问题 2: 错误的 API 服务器自动发现机制

**文件**: `src/components/MissionControl/MissionControlDashboard.tsx`, `src/components/MissionControl/AgentsPanel.tsx`

**问题**：系统使用 `window.location.host` 作为 API 服务器的回退选项，在 Electron 开发模式下指向 Vite 服务器（localhost:5173）。由于 Vite 的 SPA 回退机制对未知路由返回 200 状态，导致系统误认为 Vite 是 API 服务器。

```typescript
// 问题代码
const candidates = ['http://localhost:23001', `${window.location.protocol}//${window.location.host}`];
for (const c of candidates) {
    try {
        const r = await fetch(`${c}/api/missions`, { signal: AbortSignal.timeout(2000) });
        if (r.ok) {  // Vite 返回 200，但不是真正的 API
            url = c;
            break;
        }
    }
}
```

**修复**：移除 window.location 回退，只尝试已知的 API 端口，并验证响应内容确保是真正的 Alma API 服务器。

```typescript
// 修复代码
const candidates = ['http://localhost:23001', 'http://localhost:23002', 'http://localhost:23003'];
for (const c of candidates) {
    try {
        const r = await fetch(`${c}/api/health`, { signal: AbortSignal.timeout(2000) });
        if (r.ok) {
            const data = await r.json();
            if (data?.status === 'ok') {  // 验证是真正的 API 服务器
                url = c;
                break;
            }
        }
    }
}
```

### 问题 3: Electron 环境下的 API 连接失效

**文件**: `src/components/MissionControl/AgentsPanel.tsx`

**问题**：在 Electron 窗口环境中，`window.apiServer.getInfo()` 可能不可用，导致 baseURL 获取失败，进而无法连接到后端 API。

```typescript
// 问题代码 - 没有错误处理和回退机制
const fetchData = useCallback(async () => {
    try {
        const info = await window.apiServer.getInfo();  // 可能失败
        if (!info.baseURL) return;
        const res = await fetch(`${info.baseURL}/api/agents`);
        // ...
    }
}, []);
```

**修复**：添加完整的回退机制和错误处理，确保在各种环境下都能正确连接到 API。

```typescript
// 修复代码
const resolveBaseURL = useCallback(async (): Promise<string> => {
    if (baseURL) return baseURL;
    try {
        if (window.apiServer?.getInfo) {
            const info = await window.apiServer.getInfo();
            if (info.baseURL) {
                setBaseURL(info.baseURL);
                return info.baseURL;
            }
        }
    } catch {
        /* ignore */
    }
    // 完整的回退机制
    const candidates = ['http://localhost:23001', 'http://localhost:23002', 'http://localhost:23003'];
    for (const c of candidates) {
        try {
            const r = await fetch(`${c}/api/health`, { signal: AbortSignal.timeout(2000) });
            if (r.ok) {
                const data = await r.json();
                if (data?.status === 'ok') {
                    setBaseURL(c);
                    return c;
                }
            }
        } catch {
            /* try next */
        }
    }
    return '';
}, [baseURL]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `db0d511` | 添加 Mission Control 自动刷新和 baseURL 回退机制 |
| `70f19d8` | 移除错误的 window.location API 回退，添加健康检查验证 |
| `e490b83` | **主要修复**：统一任务状态识别，修复自动任务创建功能 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 高 | 任务控制面板无法显示正确的任务进度和状态 |
| **数据显示错误** | 高 | 所有任务显示为 0/N 完成状态，用户无法了解真实进度 |
| **连接失效** | 中 | 在开发环境下面板无法连接到正确的 API 服务器 |
| **用户困惑** | 中 | 用户看到空白或错误数据，影响项目管理决策 |

## 经验教训

### 1. 前后端状态值必须保持一致

不同组件和服务之间使用的状态值枚举必须保持同步。MissionExecutor 使用 'done'/'in-progress'，但前端 UI 期望 'completed'/'active'，这种不一致导致功能失效。

**行动项**: 建立统一的状态值常量文件，确保前后端使用相同的枚举值。

### 2. API 服务发现需要严格验证

使用 HTTP 状态码判断 API 服务器可用性是不够的，特别是在开发环境中。Vite 等开发服务器会对未知路由返回 200 状态码，导致误判。

**行动项**: 实现专用的健康检查端点，验证响应内容而非仅依赖状态码。

### 3. 环境差异需要完善的回退机制

Electron 环境与浏览器环境存在差异，不能假设某些 API（如 `window.apiServer`）始终可用。需要实现多层回退机制。

**行动项**: 为所有跨环境的功能建立标准化的回退和错误处理模式。

## 预防措施

### 短期

- [ ] 审查所有状态值枚举的一致性，建立统一的类型定义
- [ ] 为所有 API 连接添加健康检查验证
- [ ] 测试 Mission Control 在各种环境（开发/生产/Electron）下的功能

### 长期

- [ ] 建立前后端状态同步的自动化测试
- [ ] 实现统一的 API 服务发现机制，支持多环境配置
- [ ] 添加 E2E 测试覆盖 Mission Control 的完整工作流程
- [ ] 建立开发环境与生产环境的配置一致性检查

## 相关文档

- `src/components/MissionControl/MissionCard.tsx` - 任务卡片状态显示组件
- `src/components/MissionControl/MissionDetail.tsx` - 任务详情状态管理
- `src/components/MissionControl/MissionControlDashboard.tsx` - 主控制面板 API 连接
- `src/components/MissionControl/AgentsPanel.tsx` - 代理面板连接管理
- `electron/services/autoMissionService.ts` - 新增的自动任务创建服务
- `electron/services/heartbeatService.ts` - 心跳服务更新
- `electron/server.ts` - 后端服务器 API 端点和自动任务集成