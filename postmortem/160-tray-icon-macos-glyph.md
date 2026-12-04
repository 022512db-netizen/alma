# Postmortem: macOS菜单栏托盘图标样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-160 |
| **严重级别** | P3 - 低 (外观问题，不影响功能) |
| **影响范围** | 所有在 macOS 上使用托盘图标的用户 |
| **发生时间** | 2026-07-19 00:55 ~ 2026-07-19 23:08 |
| **持续时间** | 约 22 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

应用在 macOS 菜单栏显示的托盘图标一直沿用全彩应用图标，与系统原生菜单栏普遍采用的单色模板图标格格不入。为了提升视觉一致性，团队引入了专用的单色模板图标，但由于对模板图像渲染机制和菜单栏显示尺度理解不足，在不到一天内连续出现了两次图标风格回退：第一次使用的填充剪影在深色菜单栏下反转成“幽灵/骷髅”效果，给用户带来负面观感；第二次改用线稿后，纤细的线条在小尺寸下糊成一片，无法辨识。最终在第三次尝试中才确定了既符合规范又清晰友好的粗体剪影方案。

事故本身未影响核心功能，但连续的视觉缺陷损害了产品在 macOS 平台上的专业形象。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-19 00:55 | 首次引入 macOS 专用单色模板图标，替换全彩图标 | `57563acb` |
| 2026-07-19 22:58 | 修复填充剪影在深色菜单栏下的“幽灵”效果，切换为线稿风格 | `cb22c22a` |
| 2026-07-19 23:08 | 修复线稿图标在小尺寸下模糊的问题，最终采用粗体剪影+眼睛镂空 | `5b348950` |

## 根因分析

### 问题 1：macOS 托盘图标未使用模板图像，与系统规范脱节

**文件**: `electron/main.ts`

**问题**：初始实现直接使用全彩应用图标并强制缩放至 22×22，这完全违背了 macOS 人机界面指南中关于菜单栏图标的要求。macOS 菜单栏图标应当使用 Template Image（仅 Alpha 通道），以便系统根据菜单栏的明暗状态和选中状态自动着色，确保与其他应用图标保持一致的视觉风格。

```typescript
// 问题代码 — electron/main.ts:createTray()
const iconPath = getAppIconPath();
const trayIcon = nativeImage.createFromPath(iconPath);
// ...
const traySize = process.platform === 'darwin' ? 22 : 24;
const resizedIcon = trayIcon.resize({ width: traySize, height: traySize });
tray = new Tray(resizedIcon);
```

**修复**：为 macOS 单独加载一份专用的 Template Image 资源，并调用 `setTemplateImage(true)` 标记。同时调整了系统托盘图标更新逻辑，防止用户切换应用图标时 macOS 的模板图标被覆盖。

```typescript
// 修复代码 — electron/main.ts:createTray()
let trayIcon: Electron.NativeImage;
let iconPath: string;

if (process.platform === 'darwin') {
    // macOS menu bar convention: monochrome template glyph
    iconPath = getAppIconPath('darwin', 'trayIconTemplate');
    trayIcon = nativeImage.createFromPath(iconPath);
    trayIcon.setTemplateImage(true);
} else {
    iconPath = getAppIconPath();
    trayIcon = nativeImage.createFromPath(iconPath).resize({ width: 24, height: 24 });
}
tray = new Tray(trayIcon);

// 同时修复了 set-app-icon 处理器，保证 macOS 托盘图标不被运行时图标切换覆盖
if (process.platform !== 'darwin' && tray && !tray.isDestroyed()) {
    const resizedIcon = image.resize({ width: 24, height: 24 });
    tray.setImage(resizedIcon);
}
```

### 问题 2：填充剪影在深色菜单栏下反转成“幽灵”效果

**文件**: `public/AppIcons/trayIconTemplate.png`, `public/AppIcons/trayIconTemplate@2x.png`

**问题**：第一版模板图标采用实心剪影（头发全黑、面部镂空）。由于 Template Image 仅保存 Alpha 通道，在浅色菜单栏下黑色部分正常显示为黑色，面部透明呈现背景浅色；但在深色菜单栏下，系统会将非透明区域反转为白色，透明区域反转为深色，导致头发变成刺眼的白色块，面部变成幽暗的深洞，加之眼睛留白，呈现出“骷髅/幽灵”的惊悚效果。

**修复**：设计者错误地认为可以通过修改图形内容来同时满足明暗两种模式，但 Template Image 本质上无法分别控制明暗表现。最终将实心剪影替换为纯线稿，试图规避反转问题。

### 问题 3：线稿图标在小尺寸下模糊不清

**文件**: `public/AppIcons/trayIconTemplate.png`, `public/AppIcons/trayIconTemplate@2x.png`

**问题**：第二版线稿图标保留了原著角色的纤细发丝和衣领线条，在 18pt 及 @2x (36pt) 的菜单栏实际渲染尺寸下，细节完全丢失，变成一团灰蒙蒙的色块，不具备可识别性。这暴露了设计时并未在目标尺寸下预览资产的问题。

**修复**：重新设计为粗体 Q 版剪影，仅保留头部和两缕头发的轮廓，并在眼部位置精确挖出两个镂空孔洞。这样的强对比形状在 1x 和 @2x 下均清晰可辨，同时在明暗双模式下都能维持友好、可爱的吉祥物形象，眼睛镂空避免了面部变成黑洞。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `57563acb` | 引入 macOS 专用 Template Image 并调整运行时托盘更新逻辑 |
| `cb22c22a` | 将填充剪影替换为线稿，缓解深色模式下的幽灵效果 |
| `5b348950` | 最终采用粗体 Q 版剪影+眼睛镂空，确保菜单栏尺寸下清晰可辨 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉不协调** | 低 | 初始全彩图标在 macOS 菜单栏中与其他单色图标风格冲突 |
| **负面观感** | 中 | 第一版模板图标在深色模式下呈现骷髅/幽灵效果，可能让用户不适 |
| **识别困难** | 低 | 第二版线稿图标在小尺寸下模糊，降低品牌辨识度 |
| **无功能影响** | — | 整个事故期间核心功能未受影响，仅涉及视觉呈现 |

## 经验教训

### 1. 平台原生规范应作为设计准则，不可随意替代

macOS 明确要求菜单栏图标使用 Template Image。此前直接复用全彩应用图标的做法是项目早期快速实现的遗留问题，但一直未被修正。开发团队对 Electron 的 `setTemplateImage()` API 和 macOS 渲染机制缺乏了解，导致首次修复时仅替换资源而未做代码适配。

**行动项**: 梳理并文档化所有涉及平台原生外观的 Electron API 使用清单，确保新功能实现前评审是否符合对应平台 HIG。

### 2. 视觉资产必须在真实目标上下文中验证

两次图标回退均源于设计稿未在最终渲染环境（明暗菜单栏、18-36pt 实际尺寸）中预览。填充剪影在设计软件的白色画布上表现正常，但未模拟深色模式下的反转效果；线稿在高分辨率下细节清晰，但未考虑菜单栏像素尺度的降采样模糊。

**行动项**: 建立系统托盘 / 菜单栏资产的本地验证流程，要求设计同时提交浅色、深色模式以及 1x/2x 分辨率的实际截图，并强制使用 Electron 开发构建进行预览。

### 3. 增量修复应避免引入新问题，需对关联模块进行全面回归

虽然事故仅涉及图标文件替换，但第一个 Commit 同时修改了 `set-app-icon` 处理器，明确了 macOS 不再响应运行时图标切换。这一改动在后续几个小时内未被充分回归，如果当时有验证，可能更早发现后续的图标风格问题。

**行动项**: 将托盘图标显示纳入 macOS 构建的冒烟测试检查点，涵盖初始加载、浅/深色切换以及运行时应用图标变更场景。

## 预防措施

### 短期
- [ ] 为设计团队和前端开发提供 Electron Template Image 知识的内部培训，确保理解 Alpha 通道与系统着色的工作原理。
- [ ] 在 PR 模板中增加“平台视觉影响”自检项，涉及菜单栏、Dock、系统通知等系统级 UI 的变更需附带双重主题截图。
- [ ] 向图标资产仓库添加 `trayIconTemplate` 原始设计文件及导出说明，防止后续维护时再次出现尺寸或风格错误。

### 长期
- [ ] 引入基于 Resemble.js 或类似工具的视觉回归测试，对托盘、Dock 等关键 UI 元素在明暗模式下的截图进行自动化对比。
- [ ] 将应用图标体系（全彩、单色模板、简化剪影）归纳为设计令牌，统一管理各平台下不同场景使用的资产。
- [ ] 定期审查 Electron 升级带来的行为变化，尤其是与平台渲染相关的 API。

## 相关文档

- `electron/main.ts` - 托盘创建逻辑及运行时图标更新逻辑
- `public/AppIcons/trayIconTemplate.png` - macOS 菜单栏单色模板图标 (1x)
- `public/AppIcons/trayIconTemplate@2x.png` - macOS 菜单栏单色模板图标 (2x)