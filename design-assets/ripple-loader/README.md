# Ripple Loader

从 `original-ce1865427f711b18530ebb92d0a6fe8a.gif` 的 62 帧逐帧提取。原始深紫背景已移除，画布已从 800×600 收紧为正方形，并通过超采样重建透明边缘。

## 推荐用法：任意颜色

```html
<link rel="stylesheet" href="/loading/ripple-loader/ripple-loader.css" />

<span
  class="ripple-loader"
  role="status"
  aria-label="正在加载"
  style="color: #7c3aed; --ripple-loader-size: 48px"
></span>
```

- 使用 `color` 或 `--ripple-loader-color` 换色。
- 使用 `--ripple-loader-size` 调整尺寸。
- 表达加载状态时保留 `role="status"` 和清楚的 `aria-label`。
- 纯装饰场景使用 `aria-hidden="true"`。
- 需要静态图时添加 `ripple-loader--static`。
- 如果产品需要服从系统“减少动态效果”，额外添加 `ripple-loader--respect-reduced-motion`。

## 直接图片用法

直接图片版本为白色透明动画，适合深色或品牌色背景：

```html
<picture>
  <source srcset="/loading/ripple-loader/ripple-loader.webp" type="image/webp" />
  <img
    src="/loading/ripple-loader/ripple-loader.apng"
    width="64"
    height="64"
    alt="正在加载"
  />
</picture>
```

## 动画规格

- 62 个源帧
- 每帧 30ms
- 每轮 1.86s
- 无限循环
- Sprite 单帧 256×256
- Sprite 总尺寸 2560×1792
- 透明背景

## 文件

- `ripple-loader.css` — 推荐的可换色 CSS 动画。
- `ripple-loader-sprite.png` — 62 帧精细透明 Sprite。
- `ripple-loader.webp` — 透明动画 WebP。
- `ripple-loader.apng` — 透明 APNG 回退。
- `ripple-loader-poster.png` — 静态帧。

