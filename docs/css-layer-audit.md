# CSS 层级审计（2026-12-24）

`frontend/app/globals.css` 3549 行。问题不是某一行写错，是补丁层叠加：
每轮截图修复在文件尾追加一层 unlayered 规则压过前层，单源被多处派生。

## 层级图（下→上，后者覆盖前者）

```
L0 导入      tailwindcss(@layer theme/base/components/utilities)
             tw-animate-css
             @ai-design-system/react/layered.css（设计库，@layer base）
L1 令牌      :root/.dark（7-137，unlayered）
L2 调色/几何 palette 覆盖（139-322）→ design 几何材质（323-417）→ 字体（418-507）
L3 组件层    @layer base（508）+ @layer components（583-1577）
             ⚠ layered 规则输给一切 unlayered 规则，组件层实际最弱
L4 补丁带    1578-3549 unlayered，15+ 个按日期追加的补丁段，互相覆盖：
             令牌桥接→shadow 穿透→密度→滚动条→图表动效→玻璃材质(!important×~20)
             →tokens 工具类→布局v2→登录→悬停→状态规范→弹窗→氛围+胶囊顶栏
             →图表语言→深色修复→主题风格层→全主题统一层→圆角阶梯→残留收尾
```

统计：选择器 370 个（331 唯一），`!important` 75 处（多在玻璃材质段与
reduced-motion）。顶栏/侧栏选择器各被定义 3-4 次，靠文件顺序决胜。

## 本次事故根因（卡片变椭圆）

圆角有三条派生链：`--ui-radius`（设计几何）、`--ops-style-control-radius`
（主题风格，ios/glass/material = 999px 胶囊）、`--ops-radius-control`（阶梯）。
残留收尾层把 396 处 `.ops-radius`（含大卡片容器）改走 control 链，
999px 进大容器 = 椭圆。分段带灰同理：轨道 `bg-white/55` 压在有色面板上发灰。

## 单源规则（已落地）

- 圆角只许一条链：`--ops-radius-control = min(风格控件圆角, 18px)`，
  track = control+3，panel = min(面板圆角, 22px)，badge 独立。
  18px 封顶不影响 36px 高按钮的胶囊外观，大容器不再椭圆。
- 分段轨道无填充（transparent），选中项白浮起+柔影，去灰底衬。
- 新规则禁止再在文件尾追加补丁段：改对应单源变量或组件层。

## 冗余层处置

- 已删：分段三组件重复 `dark:` 类、轨道灰影 `ops-shadow-track` 引用。
- 待删（需视觉回归逐段验，不硬删）：玻璃材质段 !important（2462-2661）
  与氛围/主题风格层重叠部分；shadow 穿透段（1675）；顶栏/侧栏 3-4 次
  重复定义合并为一处。删一段跑一轮全主题截图对比再合。
