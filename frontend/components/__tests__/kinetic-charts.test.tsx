import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import {
  RollingNumber,
  UiKineticRing,
  UiLiveSpreadChart,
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
