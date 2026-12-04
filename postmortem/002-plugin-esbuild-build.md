# Postmortem: Plugin esbuild 生产构建失败

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-002 |
| **严重级别** | P1 - 高 (生产环境功能完全不可用) |
| **影响范围** | 所有使用 TypeScript 插件的生产环境用户 |
| **发生时间** | 2026-01-05 ~ 2026-01-07 |
| **持续时间** | 约 38 小时 |
| **修复尝试** | 4 次（3 次失败，1 次成功） |

## 事故描述

Plugin 系统使用 esbuild 在运行时编译 TypeScript 插件。然而，在打包的 Electron 应用中，esbuild 无法正常工作，导致用户完全无法使用 TypeScript 插件。

这是一个典型的"开发环境正常，生产环境崩溃"的问题，经历了多次错误的修复尝试才最终解决。

## 时间线

| 时间 | 事件 | Commit | 结果 |
|------|------|--------|------|
| 01-05 23:25 | 添加 esbuild 到生产依赖 | `2d27eb6` | 失败 - spawn ENOTDIR |
| 01-06 19:40 | 切换到 esbuild-wasm | `83a63b5` | 失败 - 初始化失败 |
| 01-07 12:51 | 修复 WASM 路径解析 | `fda20de` | 失败 - wasmURL 在 Node.js 不工作 |
| 01-07 13:34 | **回归原生 esbuild** | `9acc4e8` | 成功 |

## 根因分析

### 主要原因：对 Electron ASAR 打包机制理解不足

Electron 应用使用 ASAR（Atom Shell Archive）格式打包资源。原生二进制文件（如 esbuild）需要从 ASAR 中解包才能被操作系统执行。

初始配置已经正确添加了 `asarUnpack` 配置，但开发者误以为是路径解析问题，错误地尝试切换到 WASM 方案。

### 错误的修复路径

```
问题: spawn ENOTDIR 错误
  ↓ 误判
切换到 esbuild-wasm (commit 83a63b5)
  ↓ 新问题
WASM 初始化失败
  ↓ 尝试修复
添加 wasmURL 配置 (commit fda20de)
  ↓ 失败
wasmURL 是浏览器 API，在 Node.js 中不工作
  ↓ 正确方案
回到原生 esbuild，信任 asarUnpack 配置 (commit 9acc4e8)
```

### API 环境差异

`esbuild-wasm` 的 `wasmURL` 选项是为**浏览器环境**设计的，用于通过 HTTP 加载 WASM 文件。在 **Node.js/Electron 主进程**中，这个选项不起作用，因为 Node.js 直接从文件系统加载模块。

```typescript
// 这在浏览器中工作，在 Node.js 中不工作
await esbuild.initialize({
    wasmURL: `file://${wasmPath}`,  // 浏览器 API
});
```

## 复现步骤

1. 使用 `pnpm package` 构建生产版本
2. 安装并启动打包后的应用
3. 尝试加载任何 TypeScript 插件
4. 观察错误：
   - 初始：`ERR_MODULE_NOT_FOUND: Cannot find package 'esbuild'`
   - 修复后：`spawn ENOTDIR` 或 `The service is no longer running`

## 修复方案

### 最终正确的配置

**package.json**:
```json
{
  "dependencies": {
    "esbuild": "^0.27.2"
  }
}
```

**electron-builder.yml**:
```yaml
asarUnpack:
  - '**/esbuild/**'
  - '**/@esbuild/**'
```

**pluginManager.ts**:
```typescript
import * as esbuild from 'esbuild';

// 直接使用，无需特殊初始化
const result = await esbuild.build({
    entryPoints: [entryPoint],
    bundle: true,
    // ...
});
```

### 关键理解

1. `asarUnpack` 将指定的 node_modules 解包到 `app.asar.unpacked/` 目录
2. Node.js 的模块解析会自动找到解包后的原生二进制
3. 不需要手动指定路径或使用 WASM 替代方案

## 引起事故的 Commits

| Commit | 描述 | 问题 |
|--------|------|------|
| 初始实现 | esbuild 仅作为 devDependency | 生产构建中不包含 |

## 修复过程的 Commits

| Commit | 描述 | 结果 |
|--------|------|------|
| `2d27eb6` | 添加 esbuild 到 dependencies 和 asarUnpack | 部分正确，但 spawn 失败 |
| `83a63b5` | 切换到 esbuild-wasm | 错误方向 |
| `fda20de` | 修复 WASM 路径 | 无效 - API 环境错误 |
| `9acc4e8` | **回到原生 esbuild** | 最终修复 |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能不可用** | TypeScript 插件无法在生产环境编译 |
| **静默失败** | 插件加载失败但可能无明显错误提示 |
| **用户困惑** | 开发环境正常但生产环境失败 |

## 经验教训

### 1. 理解打包工具的工作原理

在使用 Electron + ASAR + 原生模块时，必须理解：
- ASAR 是一个虚拟文件系统，原生二进制不能从中直接执行
- `asarUnpack` 会将文件解包到真实文件系统
- Node.js 模块解析会自动处理解包后的路径

**行动项**: 编写 Electron 打包最佳实践文档。

### 2. 避免盲目切换技术方案

当一个方案遇到问题时，首先应该深入理解问题本质，而不是立即切换到"看起来更简单"的替代方案。

本例中，esbuild-wasm 看起来可以避免原生二进制的问题，但实际上引入了更复杂的 API 兼容性问题。

**行动项**: 建立问题诊断 checklist，强制在切换方案前完成根因分析。

### 3. API 文档要仔细阅读

`wasmURL` 选项的文档明确说明它是为浏览器环境设计的，但开发者没有仔细阅读就使用了。

**行动项**: 在引入新 API 时，必须阅读完整文档并理解其适用场景。

### 4. 测试生产构建

每次修改打包配置后，必须测试实际的生产构建，而不仅仅是开发环境。

**行动项**: 在 CI 中添加生产构建测试步骤。

## 预防措施

### 短期

- [ ] 添加生产构建的自动化测试
- [ ] 记录 Electron + 原生模块的正确配置方法
- [ ] 添加插件编译的集成测试

### 长期

- [ ] 建立打包配置变更的 review checklist
- [ ] 考虑在 CI 中运行打包后的应用进行冒烟测试
- [ ] 添加原生依赖的健康检查

## 技术细节

### ASAR 解包后的目录结构

```
/path/to/app/
├── app.asar              # 压缩的应用代码
└── app.asar.unpacked/    # 解包的原生模块
    └── node_modules/
        ├── esbuild/
        │   └── bin/
        │       └── esbuild  # 可执行的原生二进制
        └── @esbuild/
            └── darwin-arm64/  # 平台特定的二进制
```

### 为什么 spawn ENOTDIR 会发生

当 esbuild 尝试 spawn 子进程时，如果路径指向 ASAR 内部，操作系统会返回 ENOTDIR 错误，因为 ASAR 不是真实的目录。

## 相关文档

- `electron/plugins/pluginManager.ts` - 主要修改文件
- `electron-builder.yml` - 打包配置
- [esbuild WASM 文档](https://esbuild.github.io/getting-started/#wasm)
- [Electron ASAR 文档](https://www.electronjs.org/docs/latest/tutorial/asar-archives)
