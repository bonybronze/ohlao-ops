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
const mockSetPalette = vi.fn()
const mockApplyAppearanceBundle = vi.fn()
const mockResetAppearance = vi.fn()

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
    design: "ios",
    palette: "black-gold",
    pack: "frost-gold",
    density: "comfortable",
    font: "geist",
    fontSize: 16,
    setDesign: mockSetDesign,
    setPalette: mockSetPalette,
    setDensity: vi.fn(),
    setFont: vi.fn(),
    setFontSize: mockSetFontSize,
    applyAppearanceBundle: mockApplyAppearanceBundle,
    resetAppearance: mockResetAppearance,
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
  openMainInstanceConfigDialog: vi.fn(),
  useOptionalAddOwnedSite: () => ({
    openAddSite: vi.fn(),
    openAddPool: vi.fn(),
    openEditSite: vi.fn(),
    openEditPool: vi.fn(),
  }),
  useAddOwnedSite: () => ({
    openAddSite: vi.fn(),
    openAddPool: vi.fn(),
    openEditSite: vi.fn(),
  }),
}))

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: "main",
    isMainInstance: true,
    isDual: false,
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
    window.sessionStorage.clear()
    window.history.replaceState({}, "", "/")
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ops",
        title: "OPS",
        author: "ops",
        version: "1.2.0",
        repo_url: "https://github.com/margetrp-hub/ohlao-ops",
      },
      setData: vi.fn(),
    })
  })

  afterEach(() => {
    window.sessionStorage.clear()
    window.history.replaceState({}, "", "/")
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ops",
        title: "OPS",
        author: "ops",
        version: "1.2.0",
        repo_url: "https://github.com/margetrp-hub/ohlao-ops",
      },
      setData: vi.fn(),
    })
  })

  it("renders server status, settings, GitHub and version actions once", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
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

    expect(screen.getByText("OPS", { selector: "a" })).toBeInTheDocument()
    expect(screen.getByText("Sub2API 未连接")).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "系统设置" })).toHaveAttribute("href", "/settings")
    expect(screen.getByRole("link", { name: "打开 GitHub 项目仓库" })).toHaveAttribute(
      "href",
      "https://github.com/margetrp-hub/ohlao-ops",
    )
    expect(screen.queryByRole("button", { name: "关闭窗口" })).not.toBeInTheDocument()
    expect(screen.getAllByRole("link", { name: "系统设置" })).toHaveLength(1)
    expect(screen.getAllByRole("link", { name: "打开 GitHub 项目仓库" })).toHaveLength(1)
    expect(screen.getByRole("button", { name: "v1.2.0" })).toBeInTheDocument()
    expect(screen.getAllByTitle("点击检测更新")).toHaveLength(1)
  })

  it("renders Sub2API connected status without window controls", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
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

  it("opens visual theme cards picker on click and updates font size and palette via compact controls", async () => {
    mockSetFontSize.mockClear()
    mockSetDesign.mockClear()
    mockSetPalette.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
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
    const dialog = await screen.findByRole("dialog", { name: "外观设置" })
    expect(dialog).toBeInTheDocument()
    const largeFontButton = await screen.findByRole("button", { name: "大号" }, { timeout: 5000 })
    expect(screen.getByRole("button", { name: "鎏金" })).toBeInTheDocument()
    // 深浅模式切换保持在顶栏独立小图标，不在面板内重复渲染
    expect(dialog.querySelector(".ui-ap-mode-icons")).toBeNull()

    fireEvent.click(largeFontButton)
    expect(mockSetFontSize).toHaveBeenCalledWith(18)

    fireEvent.click(screen.getByRole("button", { name: "晴空蓝" }))
    expect(mockSetPalette).toHaveBeenCalledWith("ios")
  })

  it("applies the full curated combination preset while keeping mode toggle outside the panel", async () => {
    mockSetTheme.mockClear()
    mockApplyAppearanceBundle.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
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

    expect(document.title).toBe("实时监控 · OPS")

    fireEvent.click(screen.getByRole("button", { name: "外观与主题" }))
    const bundleButton = await screen.findByRole("button", { name: /黑金奢曜/ }, { timeout: 5000 })
    fireEvent.click(bundleButton)

    expect(mockApplyAppearanceBundle).toHaveBeenCalledWith({
      design: "glass",
      palette: "black-gold",
      pack: "frost-gold",
    })
    expect(mockSetTheme).toHaveBeenCalledWith("dark")
  })

  it("resets appearance settings without changing the current mode", async () => {
    mockResetAppearance.mockClear()
    mockSetTheme.mockClear()
    mockUseSystemCapabilities.mockReturnValue({
      data: {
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

    fireEvent.click(screen.getByRole("button", { name: "外观与主题" }))
    fireEvent.click(await screen.findByRole("button", { name: "恢复默认" }))

    expect(mockResetAppearance).toHaveBeenCalledOnce()
    expect(mockSetTheme).not.toHaveBeenCalled()
  })

  it("returns focus to appearance trigger on Escape and filters unsafe external version links", async () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        sub2api_connected: true,
      },
      loading: false,
    })
    mockUseAppVersion.mockReturnValue({
      data: {
        name: "ops",
        title: "OPS",
        author: "ops",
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
    await screen.findByRole("button", { name: "大号" }, { timeout: 5000 })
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

    const breadcrumbNav = screen.getByRole("navigation", { name: "当前位置" })
    expect(screen.getByRole("heading", { level: 1, name: "渠道毛利排行" })).toBeInTheDocument()
    expect(breadcrumbNav.textContent?.trim()).toBe("渠道毛利排行")
    expect(screen.getByRole("button", { name: /选择平台实例：/ })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "刷新视图" })).toBeInTheDocument()
    expect(screen.getByText("上次采集")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "更多顶栏操作" })).toBeInTheDocument()
  })

  it("highlights parent navigation icon consistently on nested sub-routes when sidebar is collapsed", () => {
    mockUseSystemCapabilities.mockReturnValue({
      data: {
        sub2api_connected: true,
      },
      loading: false,
    })

    const { unmount } = render(
      <MemoryRouter initialEntries={["/channels/pricing"]}>
        <TooltipProvider>
          <SidebarProvider defaultOpen={true}>
            <WorkspaceSidebar />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole("link", { name: "渠道管理" })).toHaveAttribute("data-active", "false")
    expect(screen.getByRole("link", { name: "实扣成本核验" })).toHaveAttribute("data-active", "true")
    unmount()

    const { unmount: unmountSub } = render(
      <MemoryRouter initialEntries={["/channels/keys"]}>
        <TooltipProvider>
          <SidebarProvider defaultOpen={true}>
            <WorkspaceSidebar />
          </SidebarProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole("link", { name: "密钥管理" })).toHaveAttribute("data-active", "true")
    unmountSub()

    render(
      <MemoryRouter initialEntries={["/channels/pricing"]}>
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
