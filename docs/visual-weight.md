# 视觉重量体系（2026-12-24）

用户反馈：「我们基本上全是白。没有视觉重量」「深浅、重心」。
根因：canvas / panel / sidebar / 顶栏胶囊全在白附近（侧栏甚至比画布亮），
状态色底衬 9% 淡染、次要数字与主数字同字重，页面没有重心。

修法：token 化阶梯，全部由主题 `--ui-*` 派生（`@layer tokens` 单源），
12 套主题包自动跟随、风格不抹平；落点改各单源定义处，不追加补丁层，
遵守 `scripts/check-css-layers.mjs` 门禁（层序 / 无 unlayered / !important 预算）。

## Token 清单

### Surface 阶梯（浅 → 深重心）

| token | 浅色派生（oklch 丝绸钛灰） | 深色派生 | 用途 |
|---|---|---|---|
| `--ops-surface-canvas` | `ui-canvas 95.5% + (ui-text 72% + ui-accent 28%) 4.5%` | `ui-canvas 94% + black 6%` | 页面清透丝绸灰底，告别死灰 |
| `--ops-surface-canvas-deep` | `ui-canvas 91.5% + (ui-text 74% + ui-accent 26%) 8.5%` | `ui-canvas 84% + black 16%` 再掺 accent 6% | 侧栏阳极氧化重心边、分段凹槽、输入凹陷 |
| `--ops-surface-panel` | `ui-surface` | `ui-surface 93% + white 7%` | 卡片/面板纯瓷内容面 + 顶部高光棱线 |
| `--ops-surface-raised` | `ui-raised 94% + ui-accent 6%` | `ui-raised 88% + white 12%` | 浮层、次按钮、顶栏高透胶囊 |
| `--ops-surface-inverse` | `ui-text 86% + ui-accent 14%` | `ui-canvas 45% + black 55%` 再掺 accent 10% | 深色锚点面（主 KPI 卡） |
| `--ops-surface-inverse-raised` | inverse 82% + white 18% | inverse 84% + white 16% | 锚点内渐变/浮起 |
| `--ops-on-inverse` / `-muted` | white / white 68% + inverse | white / white 70% + inverse | 锚点文字 |
| `--ops-inverse-border` / `--ops-shadow-inverse` | white 20% 边 + 深投影 | accent 34% 微光边 + 深投影 | 锚点立得住 |

别名接线：`--background/--card/--popover/--sidebar/--secondary/--muted`
与氛围层 `--ops-base/--ops-panel/--ops-panel-side` 全部指向阶梯 token。

### Emphasis 文字阶梯

`--ops-text-strong`（标题/主数字/次按钮字）、`--ops-text-default`（正文）、
`--ops-text-muted`（次要，浅色压深、深色提亮保对比）。

### 数字权重

`--ops-num-weight-hero:750` / `-primary:680` / `-secondary:560`，
字距 `-0.035/-0.025/-0.01em`，工具类 `.ops-num-hero/.ops-num-primary/.ops-num-secondary`
（均 tabular-nums）。主 KPI 大数字 hero、KPI 卡与次级 KPI primary、次要金额 secondary。

### 状态色（success / warning / danger / info 各四档）

`--ops-status-{s}-fg`（小字：浅色压深 18%、深色提亮 10%）、
`-bg`（底衬饱和度 15–24%，原 9%）、`-border`、`-solid`（实心配白字）、
`-on-inverse`（锚点上提亮）。`--success/--warning/--danger/--info` 别名指向 fg；
实心白字 pill 走 `.ops-status-solid-*`，不再把 `--danger` 压深牺牲小字对比。

## 落地（克制，不是全黑）

- 侧栏 = canvas-deep，比画布深一档形成重心边；导航选中 accent 15% 底 + 650 字重。
- 顶栏胶囊底衬加深：raised 90% → canvas-deep 66% 渐变，边框 foreground 20%。
- 工作台主 KPI（总余额 + 今日收入/成本）= inverse 深色锚点卡，白字大数字，
  状态金额用 on-inverse 提亮色，分隔线 inverse-border。
- 告警条按 tone 渐变状态底衬，urgent 实心 pill（solid 红 + 白字），左 bar 4px solid。
- 主按钮保持深色重量（下沿压深至 primary 84% + black）；次按钮/描边按钮
  raised 底衬 + 强边 + strong 字，与主按钮同族不白飘。
- 分段/页签轨道 canvas-deep 52% 底衬，选中 panel/raised 浮起；输入框凹陷底。
- 表头 600 字重 + canvas 底衬；hover 改 foreground 6%（白洗在深画布上发飘）。

## 对比度（派生公式核算，液态/波普/纸墨）

- 浅色：muted/canvas ≥6.3，muted/侧栏 ≥5.3，正文/侧栏 ≥10.3，白/inverse ≥14.7，
  on-inverse-muted/inverse ≥7.5；panel 对 canvas 明度比 1.18–1.28（原约 1.05）。
- 深色：muted/canvas ≥9.1，白/inverse ≥15.9，panel 对 canvas 1.21–1.31，
  inverse 靠 accent 微光边 + 投影与 panel 分开。
- 状态：fg/bg 浅色 ≥6.46、深色 ≥6.80；白/solid ≥4.83。

## 验证

`node scripts/check-css-layers.mjs`、typecheck、demo build、
`components/__tests__/visual-weight.test.tsx`；
逐页截图（工作台/经营总览/实时监控/智能调控 × 浅深 × 液态/波普/纸墨）
存 `~/workspace/ui-audit/ops-visual-weight/`。
