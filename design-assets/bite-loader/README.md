# Bite Loader

从 `original-ce8471c1523b19abe93d0597af865924.gif` 的 184 帧逐帧提取而成。原动画的咬痕、圆环形变、飞散圆点和 20ms 帧节奏都被保留；橙色背景已完全移除。默认网页实现使用 184 格透明 Sprite 和 CSS 关键帧，不依赖浏览器播放 GIF/WebP。

## 推荐用法：任意颜色

引入 `bite-loader.css`，组件会把透明动画当作 CSS Mask，用 `currentColor` 着色：

```html
<link rel="stylesheet" href="/loading/bite-loader/bite-loader.css" />

<span
  class="bite-loader"
  role="status"
  aria-label="正在加载"
  style="color: #7c3aed; --bite-loader-size: 48px"
></span>
```

- 用 `color` 或 `--bite-loader-color` 换色。
- 用 `--bite-loader-size` 改宽度；画布比例固定为 `4 / 3`。
- 纯装饰场景使用 `aria-hidden="true"`；表达加载状态时保留 `role="status"` 和清楚的 `aria-label`。
- 需要静态图时添加 `bite-loader--static`。
- 如果产品希望服从系统“减少动态效果”，额外添加 `bite-loader--respect-reduced-motion`；默认版本始终播放。

## 直接图片用法

如果背景足够深，可直接使用白色透明动画：

```html
<picture>
  <source srcset="/loading/bite-loader/bite-loader.webp" type="image/webp" />
  <img
    src="/loading/bite-loader/bite-loader.apng"
    width="80"
    height="60"
    alt="正在加载"
  />
</picture>
```

浅色或复杂背景优先使用 CSS Mask 版本，以便明确设置高对比色。

## 文件

- `bite-loader.webp` — 直接图片用法首选，400×300，透明、无限循环、3.68s。
- `bite-loader.apng` — APNG 回退，400×300，透明、无限循环、3.68s。
- `bite-loader-sprite.png` — 184 格透明逐帧 Sprite，CSS 版本的可靠动画源。
- `bite-loader-poster.png` — 减少动态效果时使用的静态帧。
- `bite-loader.css` — 184 帧 CSS 动画、`currentColor` 着色及可选 reduced-motion 处理。
- `demo.html` — 深浅、品牌色、渐变与多尺寸验证页。
- `preview-animated.webp` — 四种背景上的动态预览，仅用于查看效果。
- `preview-animated.gif` — 四种背景上的通用动态预览，便于直接打开确认动画。
- `preview.png` — 多背景静态总览。
