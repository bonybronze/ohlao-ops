import { act, fireEvent, render, within } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { RuntimeTrafficTrendChart } from "@/components/charts/runtime-charts"
import { TodayOperationsDashboard } from "@/features/ledger/today-dashboard"
import type { OHLaoBusinessAnalysisItem, OHLaoRuntimeTimelinePoint } from "@/lib/api-types"

/**
 * Issue #51：趋势图 SVG 不得随容器等比放大（viewBox 固定 560x212 时
 * 宽屏高 854px / 窄屏字号 5.6px）。绘图区应按容器实测宽度重排，
 * 高度恒定、坐标字号恒定，悬停仍对应正确采样点。
 * Issue #46：cost_coverage_incomplete 渠道在今日渠道收支图里不得标
 * 「成本倒挂」，应与表格一致显示待采完整且不判盈亏（净差/合计）。
 */

let mockWidth = 560
let resizeCallback: (() => void) | null = null

class MockResizeObserver {
  private cb: () => void
  constructor(cb: () => void) {
    this.cb = cb
    resizeCallback = cb
  }
  observe(el: Element) {
    Object.defineProperty(el, "clientWidth", { configurable: true, get: () => mockWidth })
    this.cb()
  }
  unobserve() {}
  disconnect() {}
}

function setContainerWidth(width: number) {
  mockWidth = width
  act(() => {
    resizeCallback?.()
  })
}

const timeline: OHLaoRuntimeTimelinePoint[] = Array.from({ length: 15 }, (_, i) => ({
  bucket_start: String(i),
  label: `12:${String(Math.floor(i / 3)).padStart(2, "0")}:${["00", "20", "40"][i % 3]}`,
  requests: i + 1,
  errors: 0,
  raw_errors: 0,
  error_rate: 0,
  ttft_p90_ms: 100 + i,
})) as OHLaoRuntimeTimelinePoint[]

describe("issue #51 RuntimeTrafficTrendChart 尺寸", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    resizeCallback = null
    mockWidth = 560
  })

  it("宽屏/窄屏下 viewBox 宽度跟随容器、高度恒定 148，悬停采样点不漂移", () => {
    vi.stubGlobal("ResizeObserver", MockResizeObserver)
    mockWidth = 2256
    const { container } = render(<RuntimeTrafficTrendChart windowLabel="5 分钟" timeline={timeline} />)
    const svg = container.querySelector("svg.ui-trend-svg")
    expect(svg).not.toBeNull()
    // 绘图区利用可用宽度：viewBox 宽 = 容器宽（1:1 坐标，字号/线宽不缩放）
    expect(svg?.getAttribute("viewBox")).toBe("0 0 2256 148")
    expect((svg as SVGSVGElement).style.height).toBe("148px")

    // 悬停到第 7 个采样点（PL=34, PR=40，柱步宽均分）应显示其时间标签
    const hoverAtIndex7 = (width: number) => {
      const step = (width - 74) / 15
      const x = 34 + step * 7 + step / 2
      Object.defineProperty(svg, "getBoundingClientRect", {
        configurable: true,
        value: () => ({ left: 0, top: 0, width, height: 148, right: width, bottom: 148, x: 0, y: 0, toJSON: () => ({}) }),
      })
      fireEvent.pointerMove(svg as Element, { clientX: x, clientY: 100 })
    }
    hoverAtIndex7(2256)
    expect(within(container).getByText(timeline[7].label)).toBeInTheDocument()

    // 切到窄屏：高度仍 148、viewBox 跟随、悬停仍命中第 7 点
    setContainerWidth(300)
    expect(svg?.getAttribute("viewBox")).toBe("0 0 300 148")
    expect((svg as SVGSVGElement).style.height).toBe("148px")
    hoverAtIndex7(300)
    expect(within(container).getByText(timeline[7].label)).toBeInTheDocument()
  })
})

function channel(overrides: Partial<OHLaoBusinessAnalysisItem>): OHLaoBusinessAnalysisItem {
  return {
    channel_id: 1,
    channel_name: "演示渠道",
    channel_type: "sub2api",
    account_id: 1,
    account_name: "",
    platform: "sub2api",
    schedulable: true,
    requests: 1,
    image_requests: 0,
    images: 0,
    billed_cost: 1,
    actual_cost: 1.25,
    profit_comparable: true,
    ...overrides,
  } as OHLaoBusinessAnalysisItem
}

function renderToday(channels: OHLaoBusinessAnalysisItem[]) {
  const { container } = render(
    <TodayOperationsDashboard
      businessChannels={channels}
      ownedPoolSites={[]}
      loading={false}
      collectingChannelID={null}
      onRecollect={vi.fn()}
    />,
  )
  const chart = container.querySelector(".ops-channel-compare")
  expect(chart).not.toBeNull()
  return within(chart as HTMLElement)
}

describe("issue #46 今日渠道收支图待核定状态", () => {
  it("cost_coverage_incomplete 时图表显示待采完整、不判倒挂/净差/合计净差", () => {
    const chart = renderToday([channel({ cost_coverage_incomplete: true })])
    expect(chart.getByText("待采完整")).toBeInTheDocument()
    expect(chart.queryByText(/成本倒挂/)).not.toBeInTheDocument()
    // 已采集扣费/扣款仍展示
    expect(chart.getByText("$1.00")).toBeInTheDocument()
    expect(chart.getAllByText(/\$1\.25/).length).toBeGreaterThan(0)
    // 不展示负净差判定，合计净差也不把待核定渠道算进去
    expect(chart.queryByText(/-\$0\.25/)).not.toBeInTheDocument()
    expect(chart.getAllByText(/待核定/).length).toBeGreaterThan(0)
  })

  it("核齐后（cost_coverage_incomplete=false）保留成本倒挂与负净差", () => {
    const chart = renderToday([channel({ cost_coverage_incomplete: false })])
    expect(chart.getAllByText(/成本倒挂/).length).toBeGreaterThan(0)
    expect(chart.getAllByText(/-\$0\.25/).length).toBeGreaterThan(0)
    expect(chart.queryByText("待采完整")).not.toBeInTheDocument()
  })

  it("混合渠道：合计净差只计已核定渠道，待核定单独标注", () => {
    const chart = renderToday([
      channel({ channel_id: 1, channel_name: "已核定渠道", billed_cost: 10, actual_cost: 6, cost_coverage_incomplete: false }),
      channel({ channel_id: 2, channel_name: "待核定渠道", billed_cost: 1, actual_cost: 1.25, cost_coverage_incomplete: true }),
    ])
    // 已核定净差 +$4.00（行内 + 合计）；若把待核定算入合计则为 +$3.75
    expect(chart.getAllByText(/\+\$4\.00/).length).toBeGreaterThanOrEqual(2)
    expect(chart.queryByText(/\$3\.75/)).not.toBeInTheDocument()
    expect(chart.getByText(/待核定 1 个/)).toBeInTheDocument()
  })
})
