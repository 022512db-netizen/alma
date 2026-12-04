# Postmortem: Shell 工具环境变量和路径配置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-060 |
| **严重级别** | P2 - 中等 (功能性问题) |
| **影响范围** | 所有使用 Bash 工具的用户，特别是开发模式和打包应用用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 8 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Shell 工具在不同环境下无法正确找到 alma CLI 命令，导致 Bash 工具执行失败。主要表现为：

1. **PATH 配置不完整**：alma CLI 没有被正确添加到环境变量 PATH 中，导致 "command not found" 错误
2. **ESM 兼容性问题**：在 ES 模块环境中使用了不兼容的 `__dirname` 变量，造成路径解析失败
3. **API 连接配置缺失**：alma CLI 无法找到动态端口下的 API 服务器，特别是在打包模式下
4. **跨平台路径问题**：Windows 和 Unix 系统的路径分隔符处理不一致

这些问题导致用户在使用 Bash 工具执行命令时频繁遇到命令找不到或连接失败的错误。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 17:33:56 | 修复 PATH 配置，添加多个 alma 目录 | `f2f1e75` |
| 02-11 17:34:32 | 传递 ALMA_API_URL 环境变量 | `bb710f7` |
| 02-11 17:41:15 | 修复 ESM 模块中的 __dirname 问题 | `221b4ae` |

## 根因分析

### 问题 1: PATH 环境变量配置不完整

**文件**: `electron/tools/shellManager.ts`

**问题**：原始实现只添加了单一的 alma CLI 安装目录到 PATH，但在不同安装方式和开发环境下，alma CLI 可能位于多个不同位置。

```typescript
// 问题代码
const almaBinDir = isWin
    ? path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local'), 'Alma', 'bin')
    : path.join(os.homedir(), '.local', 'bin');

const envPath = process.env.PATH || '';
const enhancedPath = envPath.includes(almaBinDir) ? envPath : `${almaBinDir}${sep}${envPath}`;
```

**修复**：添加多个可能的 alma CLI 位置，包括系统目录和应用内置目录。

```typescript
// 修复代码
const almaDirs = isWin
    ? [path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local'), 'Alma', 'bin')]
    : [
          path.join(os.homedir(), '.local', 'bin'), // installed wrapper
          '/usr/local/bin', // symlink (common on macOS)
      ];

const appBinDir = path.resolve(__dirname, '..', '..', 'bin');
const dirsToAdd = [...almaDirs, appBinDir].filter(d => !envPath.includes(d));
const enhancedPath = dirsToAdd.length > 0 ? `${dirsToAdd.join(sep)}${sep}${envPath}` : envPath;
```

### 问题 2: API 服务器连接配置缺失

**文件**: `electron/tools/shellManager.ts`

**问题**：alma CLI 需要知道 API 服务器的端口才能与主应用通信，但环境变量中没有传递这个信息，特别是在打包模式下端口是动态分配的。

```typescript
// 问题代码
return { ...process.env, PATH: enhancedPath };
```

**修复**：当 API 服务器端口可用时，通过 ALMA_API_URL 环境变量传递给 alma CLI。

```typescript
// 修复代码
return {
    ...process.env,
    PATH: enhancedPath,
    // Pass API port to alma CLI so it can find the server
    ...(process.env.API_SERVER_PORT ? { ALMA_API_URL: `http://localhost:${process.env.API_SERVER_PORT}` } : {}),
};
```

### 问题 3: ESM 模块兼容性问题

**文件**: `electron/tools/shellManager.ts`

**问题**：在 ES 模块环境中，`__dirname` 全局变量不可用，导致路径解析失败。

```typescript
// 问题代码
const appBinDir = path.resolve(__dirname, '..', '..', 'bin');
```

**修复**：使用 ES 模块兼容的 `import.meta.url` 来获取当前模块的路径。

```typescript
// 修复代码
const appBinDir = path.resolve(new URL('.', import.meta.url).pathname, '..', '..', 'bin');
```

## 复现步骤

1. 在没有正确安装 alma CLI 的环境中启动应用
2. 尝试使用 Bash 工具执行任何包含 `alma` 命令的脚本
3. 观察到 "command not found: alma" 或连接失败错误
4. 在 ES 模块环境下，可能遇到路径解析异常

## 修复方案

### 1. 多路径 PATH 增强策略

采用多目录搜索策略，覆盖所有可能的 alma CLI 安装位置：

- 用户级安装目录 (`~/.local/bin`)
- 系统级目录 (`/usr/local/bin`)
- 应用内置目录 (相对于当前模块的 `bin/` 目录)
- Windows 特定目录 (`%LOCALAPPDATA%/Alma/bin`)

### 2. 动态 API 配置传递

通过环境变量将动态分配的 API 端口传递给子进程：

```typescript
const apiUrl = process.env.API_SERVER_PORT 
    ? `http://localhost:${process.env.API_SERVER_PORT}` 
    : undefined;
```

### 3. ES 模块路径解析

使用标准的 ES 模块 API 替代 CommonJS 全局变量：

```typescript
const currentModulePath = new URL('.', import.meta.url).pathname;
const relativePath = path.resolve(currentModulePath, '..', '..', 'bin');
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f2f1e75` | 修复 PATH 环境变量，添加多个 alma CLI 搜索路径 |
| `bb710f7` | 传递 ALMA_API_URL 环境变量给子进程 |
| `221b4ae` | 修复 ES 模块中的路径解析问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | Bash 工具无法执行 alma 相关命令 |
| **开发体验** | 中 | 开发模式下命令执行失败 |
| **跨平台兼容性** | 中 | 不同操作系统下行为不一致 |
| **API 连接失败** | 中 | alma CLI 无法与主应用通信 |

## 经验教训

### 1. 环境配置需要考虑多种安装场景

不同用户可能通过不同方式安装 CLI 工具（包管理器、手动安装、符号链接等），系统需要支持多种可能的安装路径。

**行动项**: 建立标准的 CLI 工具发现机制，支持多路径搜索。

### 2. ES 模块迁移需要全面测试

从 CommonJS 迁移到 ES 模块时，所有使用 `__dirname`、`__filename` 的代码都需要更新为 `import.meta.url`。

**行动项**: 添加 ESLint 规则检测 ES 模块兼容性问题。

### 3. 动态配置需要向下传递

当应用使用动态配置（如动态端口）时，需要确保所有子进程和工具都能获取到正确的配置信息。

**行动项**: 建立统一的环境变量管理机制。

## 预防措施

### 短期

- [ ] 添加 shell 工具环境配置的单元测试
- [ ] 验证所有支持平台下的 PATH 配置
- [ ] 添加 alma CLI 连接状态检查

### 长期

- [ ] 实现 CLI 工具的自动发现和版本管理机制
- [ ] 建立跨平台环境配置的标准化流程
- [ ] 添加环境配置验证的健康检查接口

## 架构建议

### 推荐的环境配置模式

```
Shell Manager
    │
    ├─ 路径发现
    │   ├─ 系统路径 (/usr/local/bin)
    │   ├─ 用户路径 (~/.local/bin)
    │   └─ 应用路径 (./bin)
    │
    ├─ 环境变量设置
    │   ├─ PATH 增强
    │   └─ API 配置传递
    │
    └─ 跨平台兼容
        ├─ 路径分隔符处理
        └─ ES 模块路径解析
```

## 相关文档

- `electron/tools/shellManager.ts` - Shell 工具管理器主要修改
- `electron/tools/utils.ts` - 工具函数支持
- `electron/shellDetector.ts` - Shell 检测逻辑
- `electron/tools/sandboxRuntime.ts` - 沙箱运行时环境