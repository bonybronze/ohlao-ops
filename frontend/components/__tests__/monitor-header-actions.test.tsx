import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { SidebarProvider } from "@/components/ui/sidebar"
import { MonitorHeader } from "@/components/monitor/monitor-header"
import { WorkspaceSidebar } from "@/components/workspace-sidebar"

const mockUseSystemCapabilities = vi.fn()

const mockSetTheme = vi.fn()

vi.mock("next-themes", () => ({
  useTheme: () => ({
    resolvedTheme: "dark",
    setTheme: mockSetTheme,
  }),
}))

const mockSetFontSize = vi.fn()
const mockSetDesign = vi.fn()
const mockApplyAppearanceBundle = vi.fn()

vi.mock("@/components/theme-provider", () => ({
  MIN_FONT_SIZE: 13,
  MAX_FONT_SIZE: 19,
  DEFAULT_FONT_SIZE: 16,
  DESIGN_PRESETS: [
    { value: "liquid-glass", label: "液态玻璃", description: "通透磨砂折射" },
    { value: "industrial", label: "硬朗仪表", description: "0px 锐角控制台" },
  ],
  PALETTE_PRESETS: [
    { value: "glacier", label: "冰川青蓝（默认）", swatch: "#0E63E5" },
    { value: "black-gold", label: "黑金流光", swatch: "#D4AF37" },
  ],
  DENSITY_PRESETS: [
    { value: "comfortable", label: "舒适（默认）" },
    { value: "compact", label: "紧凑（高密度）" },
  ],
  FONT_PRESETS: [
    { value: "geist", label: "极简现代", sample: "Aa", family: "sans-serif" },
  ],
  FONT_SIZE_STOPS: [
    { value: 14, label: "较小" },
    { value: 16, label: "标准" },
    { value: 17, label: "偏大" },
    { value: 18, label: "大号" },
  ],
  FONT_SIZE_PRESETS: [
    { value: 14, label: "较小", shortLabel: "小 · 14px", px: 14, description: "小号" },
    { value: 16, label: "标准（默认）", shortLabel: "标准 · 16px", px: 16, description: "默认" },
    { value: 17, label: "偏大", shortLabel: "偏大 · 17px", px: 17, description: "偏大" },
    { value: 18, label: "大号", shortLabel: "大号 · 18px", px: 18, description: "大号" },
  ],
  THEME_BUNDLES: [
    {
      id: "liquid-black-gold",
      label: "黑金流光 · 液态玻璃",
      badge: "黑金融合",
      description: "曜石玻璃搭配 24K 香槟金",
      design: "liquid-glass",
      palette: "black-gold",
      mode: "dark",
      swatches: ["#0B0A08", "#E2BE68"],
    },
  ],
  useDesignPreferences: () => ({
    design: "liquid-glass",
    palette: "black-gold",
    density: "comfortable",
    font: "geist",
    fontSize: 16,
    setDesign: mockSetDesign,
    setPalette: vi.fn(),
    setDensity: vi.fn(),
    setFont: vi.fn(),
    setFontSize: mockSetFontSize,
    applyAppearanceBundle: mockApplyAppearanceBundle,
    resetAppearance: vi.fn(),
  }),
}))

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    username: "admin",
    authDisabled: true,
    logout: vi.fn(),
  }),
}))

vi.mock("@/lib/add-owned-site-context", () => ({
  useAddOwnedSite: () => ({
    openAddSite: vi.fn(),
    openAddPool: vi.fn(),
    openEditSite: vi.fn(),
  }),
}))

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: "main",
    selectInstance: vi.fn(),
  }),
}))

vi.mock("@/lib/refresh-context", () => ({
  useTriggerRefresh: () => vi.fn(),
}))

const mockUseAppVersion = vi.fn()

vi.mock("@/lib/queries", () => ({
  useChannels: () => ({ data: [], loading: false }),
  useOwnedSites: () => ({ data: [], loading: false }),
  useSystemConfig: () => ({ data: null, loading: false }),
  useMainInstanceConfig: () => ({ data: null, loading: false, refetch: vi.fn() }),
  useAppVersion: () => mockUseAppVersion(),
  useSystemCapabilities: () => mockUseSystemCapabilities(),
  useOHLaoAutopilotOverview: () => ({ data: null, loading: false }),
}))

describe("MonitorHeader top-right migrated actions", () => {
  beforeEach(() => {
    Object.defineProperty(window, "matchMedia", {
      writable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })
    delete (window as unknown as { __OHLAO_DESKTOP_FRAMELESS__?: boolean }).__OHLAO_DESKTOP_FRAMELESS__
    window.sessionStorage.clear()
    window.history.replaceState({}, "", "/")
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ohlao-ops",
        title: "OHLao Ops Desktop",
        author: "ohlao",
        version: "1.2.0",
        repo_url: "https://github.com/margetrp-hub/ohlao-ops",
      },
      setData: vi.fn(),
    })
  })

  afterEach(() => {
    delete (window as unknown as { __OHLAO_DESKTOP_FRAMELESS__?: boolean }).__OHLAO_DESKTOP_FRAMELESS__
    window.sessionStorage.clear()
    window.history.replaceState({}, "", "/")
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ohlao-ops",
        title: "OHLao Ops Desktop",
        author: "ohlao",
        version: "1.2.0",
        repo_url: "https://github.com/margetrp-hub/ohlao-ops",
      },
      setData: vi.fn(),
    })
  })

  it("renders desktop status, settings, GitHub, short brand title OHLao Ops, and quit button in header and omits them from sidebar footer", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: true,
        sub2api_connected: false,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/"]}>
        <TooltipProvider>
          <SidebarProvider>
            <WorkspaceSidebar />
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByText("OHLao Ops")).toBeInTheDocument()
    expect(screen.queryByText("OHLao Ops Desktop")).not.toBeInTheDocument()
    expect(screen.getByText("桌面版 · 本地 SQLite")).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "系统设置" })).toHaveAttribute("href", "/settings")
    expect(screen.getByRole("link", { name: "打开 GitHub 项目仓库" })).toHaveAttribute(
      "href",
      "https://github.com/margetrp-hub/ohlao-ops",
    )
    expect(screen.getByRole("button", { name: "安全退出桌面端" })).toBeInTheDocument()
    expect(screen.getAllByRole("link", { name: "系统设置" })).toHaveLength(1)
    expect(screen.getAllByRole("link", { name: "打开 GitHub 项目仓库" })).toHaveLength(1)
    expect(screen.queryByText("v1.2.0")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "v1.2.0 · ohlao" })).toBeInTheDocument()
    expect(screen.getAllByTitle("点击检测更新")).toHaveLength(1)
  })

  it("renders frameless window controls when __OHLAO_DESKTOP_FRAMELESS__ is enabled", () => {
    ;(window as unknown as { __OHLAO_DESKTOP_FRAMELESS__?: boolean }).__OHLAO_DESKTOP_FRAMELESS__ = true
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: true,
        sub2api_connected: false,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/"]}>
        <TooltipProvider>
          <SidebarProvider>
            <WorkspaceSidebar />
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole("button", { name: "最小化窗口" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "最大化窗口" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "关闭窗口" })).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "安全退出桌面端" })).not.toBeInTheDocument()
  })

  it("renders Sub2API connected status without desktop quit button when desktop_mode is false", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByText("Sub2API 已连接")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "安全退出桌面端" })).not.toBeInTheDocument()
  })

  it("remembers ?frameless=1 preview state across sub-route navigation", () => {
    window.history.replaceState({}, "", "/?frameless=1")
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: true,
        sub2api_connected: false,
      },
      loading: false,
    })

    const { unmount } = render(
      <MemoryRouter initialEntries={["/?frameless=1"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole("button", { name: "关闭窗口" })).toBeInTheDocument()
    unmount()

    window.history.replaceState({}, "", "/settings")
    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole("button", { name: "关闭窗口" })).toBeInTheDocument()
  })

  it("opens visual theme cards picker on click and updates font size via horizontal slider", async () => {
    mockSetFontSize.mockClear()
    mockSetDesign.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/runtime"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    const trigger = screen.getByRole("button", { name: "外观与主题" })
    expect(trigger).toHaveAttribute("aria-haspopup", "dialog")
    expect(trigger).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByRole("dialog", { name: "外观设置" })).not.toBeInTheDocument()

    fireEvent.click(trigger)
    expect(trigger).toHaveAttribute("aria-expanded", "true")
    expect(await screen.findByRole("dialog", { name: "外观设置" })).toBeInTheDocument()
    const slider = await screen.findByRole("slider", { name: "调整全站字体大小" }, { timeout: 5000 })
    expect(screen.getAllByText("黑金流光").length).toBeGreaterThanOrEqual(2)

    fireEvent.change(slider, { target: { value: "18" } })
    expect(mockSetFontSize).toHaveBeenCalledWith(18)

    fireEvent.click(screen.getByRole("tab", { name: "风格" }))
    fireEvent.click(screen.getByText("硬朗仪表"))
    expect(mockSetDesign).toHaveBeenCalledWith("industrial")
  })

  it("applies curated theme bundle atomically without nested transition calls and updates document.title per route", async () => {
    mockSetTheme.mockClear()
    mockApplyAppearanceBundle.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/runtime"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(document.title).toBe("实时监控 · OHLao Ops")

    fireEvent.click(screen.getByRole("button", { name: "外观与主题" }))
    const bundleButton = await screen.findByTitle("曜石玻璃搭配 24K 香槟金", {}, { timeout: 5000 })
    fireEvent.click(bundleButton)

    expect(mockApplyAppearanceBundle).toHaveBeenCalledWith({
      design: "liquid-glass",
      palette: "black-gold",
    })
    expect(mockSetTheme).toHaveBeenCalledWith("dark")
  })

  it("returns focus to appearance trigger on Escape and filters unsafe external version links", async () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ohlao-ops",
        title: "OHLao Ops",
        author: "ohlao",
        version: "1.3.5",
        latest_version: "1.3.6",
        update_available: true,
        release_url: "javascript:alert(1)",
        repo_url: "javascript:alert(2)",
      },
      setData: vi.fn(),
    })

    render(
      <MemoryRouter initialEntries={["/runtime"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    // 危险协议链接不可渲染到 href
    expect(screen.queryByRole("link", { name: /新版本/ })).not.toBeInTheDocument()
    expect(screen.getByText("新版本 1.3.6")).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "打开 GitHub 项目仓库" })).toHaveAttribute(
      "href",
      "https://github.com/margetrp-hub/ohlao-ops",
    )

    const trigger = screen.getByRole("button", { name: "外观与主题" })
    fireEvent.click(trigger)
    const dialog = await screen.findByRole("dialog", { name: "外观设置" })
    await screen.findByRole("slider", { name: "调整全站字体大小" }, { timeout: 5000 })
    await waitFor(() => {
      expect(dialog.contains(document.activeElement)).toBe(true)
    })

    fireEvent.keyDown(dialog, { key: "Escape" })
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "外观设置" })).not.toBeInTheDocument()
    })
    expect(trigger).toHaveAttribute("aria-expanded", "false")
    expect(document.activeElement).toBe(trigger)
  })

  it("renders single leaf heading, instance trigger, and mobile overflow menu on nested routes", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/analysis/channels"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole("heading", { level: 1, name: "渠道毛利排行" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /选择平台实例：/ })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "刷新视图" })).toBeInTheDocument()
    expect(screen.getByText("上次采集")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "更多顶栏操作" })).toBeInTheDocument()
  })

  it("highlights parent navigation icon consistently on nested sub-routes when sidebar is collapsed", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    const { unmount } = render(
      <MemoryRouter initialEntries={["/rates"]}>
        <TooltipProvider>
          <SidebarProvider defaultOpen={true}>
            <WorkspaceSidebar />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole("link", { name: "渠道管理" })).toHaveAttribute("data-active", "false")
    expect(screen.getByRole("link", { name: "倍率守护" })).toHaveAttribute("data-active", "true")
    unmount()

    render(
      <MemoryRouter initialEntries={["/rates"]}>
        <TooltipProvider>
          <SidebarProvider defaultOpen={false}>
            <WorkspaceSidebar />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole("link", { name: "渠道管理" })).toHaveAttribute("data-active", "true")
  })

  it("toggles light and dark theme directly from the compact header icon without opening appearance popover", () => {
    mockSetTheme.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        desktop_mode: false,
        sub2api_connected: true,
      },
      loading: false,
    })

    render(
      <MemoryRouter initialEntries={["/autopilot"]}>
        <TooltipProvider>
          <SidebarProvider>
            <MonitorHeader />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    const toggleButton = screen.getByRole("button", { name: "切换浅色模式" })
    fireEvent.click(toggleButton)
    expect(mockSetTheme).toHaveBeenCalledTimes(1)
    expect(mockSetTheme).toHaveBeenCalledWith("light")
    expect(screen.queryByRole("dialog", { name: "外观设置" })).not.toBeInTheDocument()
  })
})
