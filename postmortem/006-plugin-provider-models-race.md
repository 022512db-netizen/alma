# Postmortem: Plugin Provider Models 竞态条件

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-006 |
| **严重级别** | P1 - 高 (用户数据丢失) |
| **影响范围** | 使用插件提供商的用户 |
| **发生时间** | 2026-01-08 ~ 2026-01-09 |
| **持续时间** | 约 22 小时 |
| **修复 Commits** | 6 个 |

## 事故描述

用户配置的插件提供商模型（启用/禁用状态）会意外重置或丢失。问题在以下场景出现：

1. **切换模型后立即重置**：用户启用一个模型，几秒后它自动禁用
2. **设置保存后丢失**：修改其他设置（如语言）后，模型配置丢失
3. **快速操作时丢失**：快速连续切换多个模型时，部分更改丢失
4. **应用重启后丢失**：模型配置未持久化到数据库

这是一个典型的**竞态条件**和**数据丢失**问题组合。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-08 01:14 | 修复 undefined models 数组 | `c1cf577` |
| 01-08 01:23 | 修复数据库方法名错误 | `d692256` |
| 01-08 01:25 | 只返回启用的模型 | `84ac4f9` |
| 01-08 01:47 | 修复 WebSocket 同步竞态 | `c288891` |
| 01-09 22:02 | 保护设置更新中的模型配置 | `58a7d98` |
| 01-09 23:02 | **最终修复**：添加互斥锁 | `b6dbb1d` |

## 根因分析

### Bug 1: undefined 数组访问 (`c1cf577`)

**文件**: `src/components/settings/NewProvidersSettings.tsx`

插件提供商的 `models` 数组可能是 `undefined`，导致访问时崩溃。

```typescript
// 问题代码
const isEnabled = p.models.includes(modelId);  // p.models 可能是 undefined

// 修复代码
const currentModels = p.models || [];
const isEnabled = currentModels.includes(modelId);
```

### Bug 2: 数据库方法名错误 (`d692256`)

**文件**: `electron/server.ts`

代码调用了不存在的数据库方法。

```typescript
// 问题代码
const settings = databaseService.getAppSettings();  // 方法不存在
databaseService.saveAppSettings(data);  // 方法不存在

// 修复代码
const settings = databaseService.getSettings();
databaseService.saveSettings(data);
```

### Bug 3: 返回所有模型而非启用模型 (`84ac4f9`)

**文件**: `electron/server.ts`

`/api/models` 端点返回所有可用模型，而不是只返回用户启用的模型。

```typescript
// 问题代码
return provider.availableModels;  // 返回所有模型

// 修复代码
const enabledModels = this.getPluginProviderEnabledModels(providerId);
return enabledModels.map(id => availableModels.find(m => m.id === id));
```

### Bug 4: WebSocket 同步覆盖本地状态 (`c288891`)

**文件**: `src/components/settings/NewProvidersSettings.tsx`

这是一个经典的**乐观 UI vs 同步**竞态条件：

```
时间线：
T0: 用户切换模型 ON
T1: 乐观更新 UI 显示 ON
T2: 发送 API 请求保存
T3: API 触发 WebSocket 广播
T4: WebSocket 同步触发组件重新获取数据
T5: 获取到的旧数据覆盖乐观更新 → 显示回 OFF
T6: API 请求完成，数据库已是 ON
```

```typescript
// 问题代码
useEffect(() => {
    // WebSocket 同步时重新获取提供商
    setProviders(rawProviders);  // 覆盖了乐观更新！
}, [rawProviders]);

// 修复代码
const updatingProvidersRef = useRef<Set<string>>(new Set());

const handleModelToggle = async (providerId) => {
    updatingProvidersRef.current.add(providerId);  // 标记正在更新
    // ... API 调用
    setTimeout(() => {
        updatingProvidersRef.current.delete(providerId);
    }, 500);
};

useEffect(() => {
    setProviders(prev =>
        prev.map(p => {
            if (updatingProvidersRef.current.has(p.id)) {
                return p;  // 保持乐观状态，跳过同步
            }
            return rawProviders.find(r => r.id === p.id) || p;
        })
    );
}, [rawProviders]);
```

### Bug 5: 设置更新覆盖模型配置 (`58a7d98`)

**文件**: `electron/server.ts`

更新任何设置时，整个设置对象被替换，丢失了存储在 `plugin-provider-models:*` 键下的模型配置。

```typescript
// 问题代码
async updateSettings(req, res) {
    const newSettings = req.body;
    databaseService.saveSettings(JSON.stringify(newSettings));  // 覆盖一切
}

// 修复代码
async updateSettings(req, res) {
    const existingData = JSON.parse(databaseService.getSettings() || '{}');

    // 提取并保留 plugin-provider-models 键
    const pluginProviderKeys: Record<string, unknown> = {};
    for (const key of Object.keys(existingData)) {
        if (key.startsWith('plugin-provider-models:')) {
            pluginProviderKeys[key] = existingData[key];
        }
    }

    // 合并：新设置优先，但保留模型配置
    const mergedSettings = { ...pluginProviderKeys, ...req.body };
    databaseService.saveSettings(JSON.stringify(mergedSettings));
}
```

### Bug 6: 并发数据库写入竞态 (`b6dbb1d`)

**文件**: `electron/server.ts`

即使有了前面的修复，仍然存在数据库级别的竞态条件：

```
时间线（两个并发操作）：

操作 A: savePluginProviderEnabledModels()
  T0: 读取设置 {models: [m1]}
  T1: 添加 m2 → {models: [m1, m2]}
  T2: 写入数据库

操作 B: updateSettings()
  T0.5: 读取设置 {models: [m1]}  ← 在 A 写入前读取
  T1.5: 修改其他设置
  T2.5: 写入数据库 {models: [m1]}  ← 覆盖了 A 的更改！

结果: m2 丢失
```

修复方案是实现互斥锁：

```typescript
class Server {
    private settingsLock: Promise<void> = Promise.resolve();

    private async acquireSettingsLock(): Promise<() => void> {
        // 等待当前锁释放
        await this.settingsLock;

        // 创建新锁
        let release: () => void;
        this.settingsLock = new Promise<void>(resolve => {
            release = resolve;
        });

        return release!;
    }

    private async savePluginProviderEnabledModels(providerId, models) {
        const releaseLock = await this.acquireSettingsLock();
        try {
            // 读取-修改-写入操作
        } finally {
            releaseLock();
        }
    }

    private async updateSettings(req, res) {
        const releaseLock = await this.acquireSettingsLock();
        try {
            // 读取-修改-写入操作
        } finally {
            releaseLock();
        }
    }
}
```

## 复现步骤

### WebSocket 覆盖
1. 打开设置页面
2. 启用一个插件提供商的模型
3. 等待 1-2 秒
4. 观察：模型自动禁用

### 设置覆盖
1. 启用一些插件提供商模型
2. 修改其他设置（如语言）
3. 观察：所有启用的模型被重置

### 并发竞态
1. 快速连续点击多个模型切换
2. 观察：部分更改丢失

## 修复方案

### 乐观 UI 保护

```typescript
const updatingRef = useRef<Set<string>>(new Set());

// 开始更新时标记
function startUpdate(id: string) {
    updatingRef.current.add(id);
}

// 更新完成后延迟清除（给 WebSocket 同步时间完成）
function endUpdate(id: string) {
    setTimeout(() => {
        updatingRef.current.delete(id);
    }, 500);
}

// 同步时跳过正在更新的项
function handleSync(newData) {
    setState(prev => prev.map(item =>
        updatingRef.current.has(item.id) ? item : findNew(newData, item.id)
    ));
}
```

### 设置合并而非替换

```typescript
async function updateSettings(newSettings: Settings) {
    const existing = await getSettings();

    // 收集需要保留的键
    const keysToPreserve = Object.keys(existing).filter(k =>
        k.startsWith('plugin-provider-') ||
        k.startsWith('preserved-')
    );

    // 合并
    const preserved = pick(existing, keysToPreserve);
    const merged = { ...preserved, ...newSettings };

    await saveSettings(merged);
}
```

### 数据库操作互斥锁

```typescript
class SettingsService {
    private lock = new AsyncMutex();

    async readModifyWrite<T>(
        modify: (current: Settings) => Settings
    ): Promise<T> {
        return this.lock.runExclusive(async () => {
            const current = await this.read();
            const modified = modify(current);
            await this.write(modified);
            return modified;
        });
    }
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始实现 | 未考虑乐观 UI 与同步的交互 |
| 设置保存 | 使用替换而非合并策略 |
| 数据库访问 | 未序列化读-改-写操作 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c1cf577` | 处理 undefined models 数组 |
| `d692256` | 修正数据库方法名 |
| `84ac4f9` | 只返回启用的模型 |
| `c288891` | 保护乐观更新不被同步覆盖 |
| `58a7d98` | 保留设置更新中的模型配置 |
| `b6dbb1d` | **互斥锁防止并发写入冲突** |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据丢失** | 严重 | 模型配置丢失 |
| **用户困惑** | 高 | 设置"自动"改变 |
| **重复工作** | 中 | 需要重新配置 |

## 经验教训

### 1. 乐观 UI 需要同步保护

当同时使用乐观更新和后台同步（WebSocket、轮询）时，必须防止同步覆盖未完成的乐观更新。

**行动项**: 建立乐观 UI + 同步的标准模式。

### 2. 设置存储使用合并策略

当多个功能共享设置存储时，更新操作应该合并而非替换，以保留其他功能的数据。

**行动项**: 重构设置 API 使用显式的合并/替换语义。

### 3. 读-改-写需要原子性

涉及"读取 → 修改 → 写入"的数据库操作在并发环境中需要序列化，否则会丢失并发写入。

**行动项**: 实现通用的数据库操作锁机制。

### 4. 防御性编程处理 undefined

所有数组/对象访问都应该有后备值，特别是来自外部数据源的数据。

**行动项**: 添加 TypeScript 严格模式和 null 检查。

## 预防措施

### 短期

- [ ] 添加设置持久化的集成测试
- [ ] 添加并发操作的压力测试
- [ ] 审查所有读-改-写操作的原子性

### 长期

- [ ] 实现专用的设置管理服务
- [ ] 使用事务性数据库操作
- [ ] 添加设置变更的审计日志

## 推荐架构

```
┌─────────────────────────────────────────────────┐
│                Settings Service                  │
├─────────────────────────────────────────────────┤
│  ┌─────────────┐  ┌─────────────┐             │
│  │   General   │  │   Plugin    │  ...         │
│  │  Settings   │  │   Models    │              │
│  └──────┬──────┘  └──────┬──────┘             │
│         │                │                      │
│         └────────┬───────┘                      │
│                  ▼                              │
│         ┌───────────────┐                       │
│         │  Mutex Lock   │                       │
│         └───────┬───────┘                       │
│                 ▼                               │
│         ┌───────────────┐                       │
│         │   Database    │                       │
│         └───────────────┘                       │
└─────────────────────────────────────────────────┘
```

## 相关文档

- `electron/server.ts` - 后端设置管理
- `src/components/settings/NewProvidersSettings.tsx` - 前端设置 UI
- `electron/plugins/providerRegistry.ts` - 插件提供商注册
