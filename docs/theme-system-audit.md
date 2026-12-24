# 主题系统审计（2026-12-24）

用户反馈三条同源：点缀色没必要单独选、切波普风格丢失、多层开关弄混。

## 混淆点（审计结论）

旧系统有 7 层开关互相覆盖：

| 层 | 旧入口 | 问题 |
|---|---|---|
| 主题包 pack | 外观面板主题卡 | 只应用 design+palette+mode，包内 font/headingFont/material/decoration/buttonFeel/motion 全部丢弃 |
| 设计 design | 内部状态（面板无入口） | 与包绑定但可被旧存储改写 |
| 调色/点缀色 palette | 外观面板色点 | 与包重复：包已带配色，再单独选必然混搭（波普+炭墨） |
| 字体 font | 外观面板字体行 | 与包重复：选纸墨包字体不跟走，还能再改乱 |
| 浅/深 mode | 顶栏图标 | 正常，独立层 |
| 字号/密度 | 外观面板 | 正常，可读性层 |
| 氛围底色 base | 已定版 ambient | 对所有设计统一面板边框/阴影/顶栏胶囊，抹平风格 |

风格丢失的 CSS 根因：

1. 设计库主题 token 在 `@layer base`，ops `globals.css` 无层级，天然压过；
2. ops 设计覆盖只写了 ios/glass/material/bento/atelier/astryx/obsidian/nexus/geist/carbon，**brutal（波普）与 base 完全没有覆盖**；
3. 氛围层（文件尾部）对所有设计统一 `1px` 细边、柔影、999px 玻璃胶囊顶栏；
4. 深色 `--brand/--primary` 写死 `#2f7cf6`，除黑金外覆盖所有主题点缀色；
5. 字体栈只定义 geist/system/editorial/mono，包字体（space-grotesk、noto-serif、fraunces、plex-mono 等）无栈定义。

## 定版层级

用户层（外观面板只暴露）：

1. **主题包** —— 唯一风格入口，一次选定整套
2. **浅/深** —— 独立开关
3. **字号 / 密度** —— 可读性开关，不属风格

内部层（全部由主题包派生，不再单独可选）：
`design`（几何/材质）· `palette`（配色含点缀色）· `font` / `headingFont` ·
`material` · `decoration` · `buttonFeel` · `motion`

## 本次改动

- 外观面板删「点缀色」与「字体」选择（`palettes={[]}` / `fonts={[]}`），
  删 `setDesign/setPalette/setFont` 公开 API 与未用预设导出；
- `applyAppearanceBundle` 整套应用包字段，`ThemeTokens` 写全
  `data-ui-design/palette/pack/font/heading-font/material/decoration/button-feel/motion`；
- 旧存储迁移：已选主题包时 design/palette/font 以包为准，旧独立改动丢弃；
- `globals.css` 末尾新增「主题风格层」：12 套设计各自的圆角/边框宽色/
  卡片与按钮阴影/顶栏形态/导航圆角/标题字重/卡片密度，通用规则落到
  卡片/侧栏/顶栏/按钮/输入框/徽章/导航；字体栈全覆盖；装饰底纹
  （网格/网点/扁平去光晕）；动效性格 crisp/soft；按钮手感 stamp/flat；
- 深色主色改跟随调色，仅蓝系（ios/glacier）保留提亮蓝。

## 验收口径

每套主题截图可辨：波普=2px 黑边+硬偏移阴影+方顶栏；
墨界=锐角+网格底+零阴影；纸墨=衬线标题+朱砂+印章按钮影；
液态/霜降=胶囊顶栏+玻璃高光；便当=大圆角柔影无边框；
废土=直角+等宽字体；曜石=极光描边。

## 全主题×全页面审查（2026-12-24）

12 主题包 × 17 页浅色 + 每主题深色 4 关键页 = 252 截图逐页审查
（脚本 `ops-theme-audit.mjs`，截图与 results.json 在工作区 ui-audit）。
无横向溢出、无缺页、无控制台错误；12 套风格指纹可辨
（圆角 0–22px、顶栏形态、字体、accent 各异）。

发现并修复的混搭：
1. 面板掺暖调洗色，冷色主题顶栏/卡片仍暖白，与侧栏/底色不一致
   → 面板/侧栏/底色纯由 `--ui-surface/--ui-canvas` 派生。
2. ops-surface 条（告警条/下方 details）与趋势 craft 卡不吃风格边框宽/深色边框，
   craft 外层双影异圆角 → 所有表面同边框/圆角/阴影/底色，外层去影。
3. 左上角 brand 块恒黑方块 → 跟 accent + 控件圆角 + 按钮阴影。
4. 深色主按钮白字压浅 accent（墨界/玄枢近白底白字）、「添加实例」硬编码
   text-white、导航徽章白字压浅粉（1.79）→ 深色前景按调色深字、
   状态色压深、改 text-brand-foreground。
