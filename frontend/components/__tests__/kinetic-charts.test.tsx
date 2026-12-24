import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import {
  RollingNumber,
  UiKineticRing,
  UiLiveSpreadChart,
  UiMagneticWaffle,
  UiTactileDumbbell,
  UiWaterfallBridge,
  monotoneBezierPath,
} from "@/components/charts/kinetic"

describe("Kinetic visualization component suite", () => {
  it("generates monotonic cubic Bezier paths safely for 0, 1, 2, and N points", () => {
    expect(monotoneBezierPath([])).toBe("")
    expect(monotoneBezierPath([{ x: 10, y: 20 }])).toBe("M 10.00 20.00")
    expect(monotoneBezierPath([{ x: 0, y: 0 }, { x: 10, y: 20 }])).toBe("M 0.00 0.00 L 10.00 20.00")
    const path = monotoneBezierPath([
      { x: 0, y: 100 },
      { x: 50, y: 40 },
      { x: 100, y: 40 },
      { x: 150, y: 80 },
    ])
    expect(path).toContain("C ")
    expect(path).not.toContain("NaN")
  })

  it("renders accessible RollingNumber text with identical fixed box geometry in rolling and instant modes", () => {
    const { container, rerender } = render(<RollingNumber value="$215.0000" />)
    expect(screen.getByText("$215.0000")).toBeInTheDocument()
    const rollingRoot = container.firstElementChild as HTMLElement
    expect(rollingRoot.className).toContain("h-[1.12em]")

    rerender(<RollingNumber value="$215.0000" instant />)
    expect(screen.getByText("$215.0000")).toBeInTheDocument()
    const instantRoot = container.firstElementChild as HTMLElement
    expect(instantRoot.className).toContain("h-[1.12em]")
  })

  it("renders UiLiveSpreadChart in both spread and dual-axis modes and supports keyboard scrubbing and toggles", () => {
    const { rerender } = render(
      <UiLiveSpreadChart
        title="每日收入、成本与利润趋势"
        points={[
          { label: "12-01", primary: 120, secondary: 80, spread: 40 },
          { label: "12-02", primary: 90, secondary: 105, spread: -15, alert: true },
          { label: "12-03", primary: 150, secondary: 95, spread: 55 },
        ]}
      />,
    )

    expect(screen.getByText("每日收入、成本与利润趋势")).toBeInTheDocument()
    const ribbonBtn = screen.getByRole("button", { name: "差值带" })
    expect(ribbonBtn).toHaveAttribute("aria-pressed", "true")
    fireEvent.click(ribbonBtn)
    expect(ribbonBtn).toHaveAttribute("aria-pressed", "false")

    const stage = screen.getByRole("region", { name: /每日收入、成本与利润趋势/ })
    fireEvent.keyDown(stage, { key: "ArrowLeft" })
    expect(screen.getByText(/12-02 · 两账有差/)).toBeInTheDocument()

    // 单点边界与异量纲 dual-axis 模式不应崩溃或出现 NaN
    rerender(
      <UiLiveSpreadChart
        title="资金与成本趋势"
        mode="dual-axis"
        points={[{ label: "12-01", primary: 800, secondary: 12 }]}
      />,
    )
    expect(screen.getByText("资金与成本趋势")).toBeInTheDocument()
  })

  it("renders UiTactileDumbbell with inverted highlighting and click-to-pin attribution", () => {
    render(
      <UiTactileDumbbell
        title="今日渠道收支对比"
        rows={[
          {
            id: "madou",
            name: "麻豆 Sub2API",
            primary: 65,
            secondary: 45,
            profitRate: 20 / 65,
            detailNote: "主力盈利通道",
            detailMeta: "1,200 请求",
          },
          {
            id: "six",
            name: "SIX Relay",
            primary: 35,
            secondary: 42,
            profitRate: -7 / 35,
            detailNote: "成本高于计费导致倒挂",
            detailMeta: "800 请求",
          },
        ]}
      />,
    )

    // 静息提示态 -> 悬停倒挂渠道 -> 点击锁定盈利渠道（底部归因条固定 h-9 零跳动）
    const detailBar = document.querySelector('[data-slot="dumbbell-detail-bar"]') as HTMLElement
    expect(detailBar).toBeInTheDocument()
    expect(detailBar.className).toContain("h-11")
    expect(detailBar.className).toContain("flex-nowrap")
    expect(screen.getByText(/悬停或点击任意渠道行/)).toBeInTheDocument()

    const sixRow = screen.getByText("SIX Relay").closest('[role="button"]')!
    fireEvent.pointerEnter(sixRow)
    expect(screen.getByText("成本高于计费导致倒挂")).toBeInTheDocument()
    expect((document.querySelector('[data-slot="dumbbell-detail-bar"]') as HTMLElement).className).toContain("h-11")

    const madouRow = screen.getByText("麻豆 Sub2API").closest('[role="button"]')!
    fireEvent.pointerEnter(madouRow)
    fireEvent.click(madouRow)
    expect(madouRow).toHaveAttribute("data-pinned", "true")
    expect(screen.getByText("主力盈利通道")).toBeInTheDocument()
  })

  it("renders UiKineticRing and switches center readout on legend hover", () => {
    render(
      <UiKineticRing
        title="账期收支与成本结构"
        centerLabel="综合毛利率"
        centerValue="25.0%"
        slices={[
          { name: "经营净利润", value: 25, color: "var(--success)" },
          { name: "渠道采购成本", value: 75, color: "var(--warning)" },
        ]}
      />,
    )

    expect(screen.getByText("综合毛利率")).toBeInTheDocument()
    expect(screen.getAllByText("25.0%").length).toBeGreaterThanOrEqual(1)

    fireEvent.pointerEnter(screen.getByText("渠道采购成本").closest("li")!)
    expect(screen.getAllByText("75.0%").length).toBeGreaterThanOrEqual(1)
  })

  it("renders UiMagneticWaffle with exact 100 cells and supports click category lock", () => {
    render(
      <UiMagneticWaffle
        title="今日用量分布"
        highlightLabel="管理员占比"
        highlightValue="14.0%"
        categories={[
          { name: "客户按量扣费", value: 86, color: "var(--foreground)" },
          { name: "管理员用量", value: 14, color: "var(--chart-3)" },
        ]}
      />,
    )

    const grid = screen.getByRole("group", { name: /100 格占比矩阵/ })
    expect(grid.querySelectorAll("button")).toHaveLength(100)

    const adminBtn = screen.getByRole("button", { name: /管理员用量.*14\.0%/ })
    fireEvent.click(adminBtn)
    expect(adminBtn).toHaveAttribute("aria-pressed", "true")
  })

  it("renders UiWaterfallBridge across $0 waterline cleanly when toggling active steps", () => {
    const { rerender } = render(
      <UiWaterfallBridge
        steps={[
          { id: "online", label: "在线支付", delta: 30, kind: "inflow", active: true },
          { id: "cdk", label: "CDK", delta: 20, kind: "inflow", active: false },
          { id: "out", label: "实付支出", delta: -90, kind: "outflow", active: true },
          { id: "net", label: "净结余", delta: 0, kind: "total" },
        ]}
      />,
    )

    expect(screen.getByRole("img", { name: "现金流递进瀑布桥" })).toBeInTheDocument()
    expect(screen.getByText("-$60.0")).toBeInTheDocument()

    // 底部单步明细微行静息态已常驻固定 h-7，悬停柱体时不增删 DOM 节点（零卡片跳动）
    const footerSlot = document.querySelector('[data-slot="waterfall-footer"]') as HTMLElement
    expect(footerSlot).toBeInTheDocument()
    expect(footerSlot.className).toContain("h-10")
    expect(screen.getByText("悬停柱体查看分步累计")).toBeInTheDocument()

    const firstBar = document.querySelector(".ops-wf-bar")!.parentElement!
    fireEvent.pointerEnter(firstBar)
    expect(document.querySelector('[data-slot="waterfall-footer"]')).toBe(footerSlot)
    expect(screen.getByText(/\+\$30\.0000 → 累计 \$30\.0000/)).toBeInTheDocument()

    rerender(
      <UiWaterfallBridge
        steps={[
          { id: "online", label: "在线支付", delta: 30, kind: "inflow", active: true },
          { id: "cdk", label: "CDK", delta: 20, kind: "inflow", active: true },
          { id: "out", label: "实付支出", delta: -90, kind: "outflow", active: true },
          { id: "net", label: "净结余", delta: 0, kind: "total" },
        ]}
      />,
    )
    expect(screen.getByText("-$40.0")).toBeInTheDocument()
  })
})
