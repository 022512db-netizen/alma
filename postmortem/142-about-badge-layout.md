# Postmortem: 关于页徽章与 Logo 展示样式问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-142 |
| **严重级别** | P3 - 低到中等（UI 展示缺陷，不影响核心功能但影响品牌呈现与可读性） |
| **影响范围** | 所有访问“设置 > 关于”页面的用户；影响 Alma Logo 与 “Fable 5 Verified” 徽章的展示层级、可读性与视觉间距 |
| **发生时间** | 2026-06-13 23:25 ~ 2026-06-14 00:10 |
| **持续时间** | 约 45 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

“关于”页中的品牌展示区域存在一组连续的视觉设计问题，主要集中在 Alma Logo 与 “Fable 5 Verified” 徽章的组合方式不合理。最初实现将信息密度较高的徽章缩放后用于角标式展示，导致徽章内部文字难以辨认；随后虽然调整为与 Logo 并排展示，但两者尺寸差过小，主次关系仍不清晰，Logo 未能承担页面主视觉角色；最后又发现徽章源 PNG 存在较大的上下透明留白，使得即使 CSS 高度设置正确，实际可见内容仍显得偏矮，造成组件间距松散、视觉重心异常。

该问题不影响应用业务逻辑、数据一致性或功能可用性，但直接影响：
1. 关于页品牌资产的专业呈现；
2. 徽章文案 “Fable 5 Verified” 的可读性；
3. Logo 与认证徽章之间的视觉层级；
4. 组件间距与页面整体精致度。

从事故性质看，这是一个**静态资源与界面布局协同不足**导致的 UI 质量问题：既有布局策略不当，也有资源素材本身未针对真实展示尺寸做裁切优化。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-06-13 | fix(about): Fable 5 徽章改为与 logo 并排展示，logo 为主、徽章可读 | `0c11a9fc` |
| 2026-06-13 | fix(about): 拉开 logo 与徽章的大小差，明确主次 | `47bf643d` |
| 2026-06-14 | fix(about): 裁掉徽章 PNG 上下透明留白，收紧间距 | `7561c2af` |

## 根因分析

### 核心问题：将高信息密度徽章按“角标思路”处理，导致可读性与层级同时失衡

本次事故并非单一代码错误，而是一个逐步暴露的设计实现问题，具体包括：

- **布局模型选择错误**：将内容复杂的认证徽章视为可缩小的装饰元素，而不是需要最小可读尺寸保证的信息元素；
- **视觉比例估计偏差**：虽然引入了并排布局，但初始尺寸 96/80 在真实界面中缺乏足够层级差；
- **静态资源质量问题**：徽章 PNG 自带大面积透明留白，导致 CSS 盒模型尺寸与用户实际看到的内容尺寸不一致；
- **组件实现缺乏资源适配意识**：仅调整 `h-*` 类无法弥补素材本身边界不紧的问题。

下面按具体问题拆解。

---

### 问题 1: 认证徽章被缩放为过小展示，文字信息不可读

**文件**: `src/components/settings/AboutSettings.tsx`

**问题**：  
最初“关于”页只展示认证徽章图片，且尺寸固定为 `h-24 w-24`。根据提交说明，之前的实现还曾采用将徽章塞入 logo 右下角的思路，使复杂的圆形印章在小尺寸下显示，导致 “Fable 5 Verified” 文字糊成一团。即使在当前 diff 中看到的是一个独立 96x96 徽章，其本质问题仍是：**把高信息密度图形按低信息密度图标处理**，未保证徽章文案的最小可读尺寸，也没有同时呈现 Alma 主 Logo，导致页面品牌结构不完整。

```typescript
// 问题代码
<img
    src={fable5VerifiedBadge}
    alt="Fable 5 Verified"
    title="Fable 5 Verified"
    draggable={false}
    className="h-24 w-24 select-none self-start"
/>
```

**修复**：  
改为并排展示 Alma Logo 与 Fable 5 徽章，通过容器 `flex` 布局将两者拆分为独立视觉元素。同时引入 `settings` 中的 `appIcon` 配置，根据当前图标主题选择 `almaLogo` 或 `almaAlt1Logo`，使关于页展示与用户当前应用图标风格一致。这样既恢复了品牌主视觉，也为徽章提供了足够展示空间。

```typescript
// 修复代码
export function AboutSettings({ settings }: AboutSettingsProps) {
    const { t } = useI18n();
    const appLogo = (settings.general?.appIcon ?? 'default') === 'alt1' ? almaAlt1Logo : almaLogo;
```

```typescript
// 修复代码
<div className="flex items-center gap-4">
    <img src={appLogo} alt="Alma" draggable={false} className="h-24 w-24 shrink-0 select-none rounded-2xl" />
    <div className="h-12 w-px shrink-0 bg-border" aria-hidden />
    <img
        src={fable5VerifiedBadge}
        alt="Fable 5 Verified"
        title="Fable 5 Verified"
        draggable={false}
        className="h-20 w-20 shrink-0 select-none"
    />
</div>
```

---

### 问题 2: Logo 与徽章尺寸过于接近，视觉主次不明确

**文件**: `src/components/settings/AboutSettings.tsx`

**问题**：  
在第一次修复后，布局虽然从“单徽章/角标思路”升级为“Logo + 分隔线 + 徽章”并排方案，但尺寸设置为 Logo `96px`、徽章 `80px`，两者实际视觉体量过于接近。提交信息明确指出：**96/80 在视觉上几乎一样大**。这会导致两个问题：

1. 用户无法快速识别 Alma Logo 是页面主品牌元素；
2. 徽章从“认证背书”错误地变成与 Logo 争夺注意力的主体。

从根因上看，这是典型的**按像素尺寸等比思考，而非按视觉重量设计**。图形元素的视觉感知并不完全等于数值尺寸，尤其当 Logo 为规整方形、徽章为细节较多的图像时，二者 16px 的差异不足以形成层级。

```typescript
// 问题代码
<div className="flex items-center gap-4">
    <img src={appLogo} alt="Alma" draggable={false} className="h-24 w-24 shrink-0 select-none rounded-2xl" />
    <div className="h-12 w-px shrink-0 bg-border" aria-hidden />
```

**修复**：  
将 Logo 放大到 `128px`，保留徽章在 `80px` 的可读下限附近，并同步提高分隔线高度与元素间距，使视觉层级达到更清晰的约 `1.6x` 比例。该修复的核心是：**明确页面中 Logo 是主角，徽章是背书信息**。

```typescript
// 修复代码
<div className="flex items-center gap-5">
    <img src={appLogo} alt="Alma" draggable={false} className="h-32 w-32 shrink-0 select-none rounded-3xl" />
    <div className="h-16 w-px shrink-0 bg-border" aria-hidden />
```

---

### 问题 3: 徽章 PNG 存在大量透明留白，导致实际可见内容偏矮、间距失真

**文件**: `public/fable-5-verified-badge.png`, `src/components/settings/AboutSettings.tsx`

**问题**：  
在第二次修复后，页面仍存在观感不紧凑的问题。根本原因不是 flex 布局本身，而是徽章素材文件包含了明显的上下透明留白。提交说明给出了明确数据：原始图片从 `2172x724` 裁到 `2047x348`，说明原图内容仅占画布高度约 48%，上下各约 26% 是透明区域。

这意味着即使前端设置相同的 `height`，浏览器仍会按整张 PNG 画布参与布局，而不是按真正可见的 pill 内容参与布局。结果是：

- 用户看到的徽章实际比设想更“矮”；
- 组件间距被透明像素放大；
- 分隔线、Logo 与徽章之间的垂直对齐观感异常；
- 开发者通过继续调大 CSS 尺寸的方式难以精确修正。

这是一个典型的**静态资源边界未清理导致的布局假象**问题。

```typescript
// 问题代码
className="h-12 w-auto select-none self-start"
```

**修复**：  
从资源层面对 PNG 进行裁边，去除上下透明留白，使图片边界贴合实际内容；随后在前端将高度调整为 `h-8`，把视觉间距交由 `flex gap` 而不是透明画布承担。这样布局系统与视觉内容边界重新一致，间距控制恢复可预测性。

```typescript
// 修复代码
className="h-8 w-auto select-none self-start"
```

同时，对应的二进制资源文件也进行了更新：

- `public/fable-5-verified-badge.png`：裁掉上下透明留白，使内容边界更紧。

---

### 问题 4: 关于页未复用应用图标配置，导致品牌展示与用户当前主题选择可能不一致

**文件**: `src/components/settings/AboutSettings.tsx`

**问题**：  
在原实现中，`AboutSettings` 组件未使用 `settings` 参数：

```typescript
// 问题代码
export function AboutSettings(props: AboutSettingsProps) {
    void props;
```

这意味着“关于”页无法根据用户当前选择的应用图标变体来展示相应 Logo，品牌呈现是静态且脱离用户配置状态的。虽然这不是导致可读性问题的唯一原因，但它放大了“关于”页展示不完整”的问题：页面既没有突出主 Logo，也没有与实际应用外观保持一致。

**修复**：  
显式解构 `settings`，并依据 `settings.general?.appIcon` 选择默认 Logo 或 `alt1` 版本。这样“关于”页的品牌展示与系统实际状态一致，页面可信度和整体一致性得到提升。

```typescript
// 修复代码
export function AboutSettings({ settings }: AboutSettingsProps) {
    const { t } = useI18n();
    const appLogo = (settings.general?.appIcon ?? 'default') === 'alt1' ? almaAlt1Logo : almaLogo;
```

## 修复方案

### 1. 从“单图缩放”改为“主 Logo + 背书徽章”并排布局

将徽章从可能的角标化/小尺寸展示方式中解耦，改为与 Alma Logo 并列展示，通过视觉分工解决“既要显示品牌、又要显示认证”的冲突。

### 2. 用明确比例建立视觉层级

将 Logo 放大到 `128px`，徽章保留在可读阈值，避免两个元素争夺主次。分隔线高度和间距同步调整，增强结构感。

### 3. 从资源源头清理透明留白

不仅调整 CSS，还修正 `public/fable-5-verified-badge.png` 本身的透明边界，保证布局引擎看到的边界与用户看到的内容一致。

### 4. 让关于页跟随用户图标配置

通过 `settings.general?.appIcon` 动态选择 `almaLogo` / `almaAlt1Logo`，提升界面一致性与品牌完整性。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `0c11a9fc` | fix(about): Fable 5 徽章改为与 logo 并排展示，logo 为主、徽章可读 |
| `47bf643d` | fix(about): 拉开 logo 与徽章的大小差，明确主次 |
| `7561c2af` | fix(about): 裁掉徽章 PNG 上下透明留白，收紧间距 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **徽章可读性下降** | 中 | “Fable 5 Verified” 文案在小尺寸/不合理展示方式下难以辨认 |
| **品牌层级不清** | 中 | Logo 与徽章大小过于接近，用户难以快速识别主品牌元素 |
| **页面视觉不协调** | 中 | 透明留白导致徽章实际显示偏矮，布局显得松散、重心不稳 |
| **界面一致性不足** | 低 | 关于页未跟随用户应用图标设置，品牌展示与当前图标主题可能不一致 |
| **功能影响** | 低 | 不影响业务功能、数据处理或导航流程，仅影响展示质量 |

## 经验教训

### 1. 高信息密度图形必须按“最小可读尺寸”设计

认证徽章不是普通装饰图标，其内部往往包含文字、边框、形状识别特征。只按固定像素缩放，而不验证可读性，容易在视觉上“有显示”，但在信息传达上“等于没显示”。

**行动项**: 为徽章、印章、带文字标识类素材建立最小可读尺寸规范，并在 UI 评审中检查实际截图而非仅看代码数值。

### 2. 视觉层级不能只看像素差，要看感知差

96px 与 80px 在代码上差异明确，但在实际页面中可能不足以拉开主次。设计实现时应同时考虑形状、细节密度、留白比例和周边结构，而不是机械地比较数字。

**行动项**: 为品牌展示组件建立“视觉层级评审”清单，包括主元素、辅助元素、分隔符、间距与可读性验证。

### 3. 静态资源本身也是布局系统的一部分

PNG 的透明边界、裁切范围、内容居中方式都会直接影响最终排版效果。仅通过 CSS 调尺寸，无法解决源图边界错误带来的布局问题。

**行动项**: 将图片资源检查纳入提交流程，要求对品牌素材进行边界裁切、透明留白审查和多尺寸预览。

### 4. 设置页展示应复用真实配置状态

“关于”页属于品牌说明页面，其展示应与当前应用配置一致，否则用户会产生“页面是静态拼贴”的感受，降低整体完成度。

**行动项**: 审查所有设置页、关于页、欢迎页中的品牌资产调用方式，优先复用用户当前主题与图标配置。

## 预防措施

### 短期
- [ ] 为 `AboutSettings` 增加视觉回归截图测试，覆盖默认图标与 `alt1` 图标两种场景
- [ ] 建立品牌素材检查清单，包含最小展示尺寸、透明边界、内容裁切与暗色/亮色背景预览
- [ ] 对“关于”页进行多分辨率人工验收，确认 Logo、分隔线、徽章在常见窗口尺寸下的观感一致

### 长期
- [ ] 建立统一的品牌展示组件，封装 Logo、认证徽章、分隔线、尺寸比例与布局规则，避免页面各自实现
- [ ] 引入视觉回归测试流程，对设置页、欢迎页、关于页等静态界面进行自动截图比对
- [ ] 为静态资源建立设计交付规范，要求输出已裁边、可直接用于前端布局的最终资产
- [ ] 在设计评审和前端评审之间增加“实机预览”环节，避免仅基于设计稿或代码数值判断最终效果

## 相关文档

- `src/components/settings/AboutSettings.tsx` - 关于页组件，负责 Logo、徽章、版本信息等展示
- `public/fable-5-verified-badge.png` - Fable 5 Verified 徽章图片资源，最终被裁切去除透明留白
- `public/AppIcons/alma.png` - 默认 Alma Logo 资源
- `public/AppIcons/alma-alt1.png` - `alt1` 变体 Alma Logo 资源