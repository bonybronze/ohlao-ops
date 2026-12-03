import { render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { SidebarProvider } from "@/components/ui/sidebar"
import { MonitorHeader } from "@/components/monitor/monitor-header"
import { WorkspaceSidebar } from "@/components/workspace-sidebar"

const mockUseSystemCapabilities = vi.fn()

vi.mock("next-themes", () => ({
  useTheme: () => ({
    resolvedTheme: "dark",
    setTheme: vi.fn(),
  }),
}))

vi.mock("@/components/theme-provider", () => ({
  DESIGN_PRESETS: [],
  PALETTE_PRESETS: [],
  DENSITY_PRESETS: [],
  FONT_PRESETS: [],
  FONT_SIZE_PRESETS: [
    { value: "sm", label: "较小", shortLabel: "小 · 14px", px: 14, description: "小号" },
    { value: "md", label: "标准（默认）", shortLabel: "标准 · 16px", px: 16, description: "默认" },
    { value: "lg", label: "偏大", shortLabel: "偏大 · 17px", px: 17, description: "偏大" },
    { value: "xl", label: "大号", shortLabel: "大号 · 18px", px: 18, description: "大号" },
  ],
  THEME_BUNDLES: [],
  useDesignPreferences: () => ({
    design: "liquid-glass",
    palette: "black-gold",
    density: "comfortable",
    font: "geist",
    fontSize: "md",
    setDesign: vi.fn(),
    setPalette: vi.fn(),
    setDensity: vi.fn(),
    setFont: vi.fn(),
    setFontSize: vi.fn(),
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

vi.mock("@/lib/queries", () => ({
  useChannels: () => ({ data: [], loading: false }),
  useOwnedSites: () => ({ data: [], loading: false }),
  useSystemConfig: () => ({ data: null, loading: false }),
  useMainInstanceConfig: () => ({ data: null, loading: false, refetch: vi.fn() }),
  useAppVersion: () => ({
    data: {
      name: "ohlao-ops",
      title: "OHLao Ops Desktop",
      author: "ohlao",
      version: "1.2.0",
      repo_url: "https://github.com/margetrp-hub/ohlao-ops",
    },
    setData: vi.fn(),
  }),
  useSystemCapabilities: () => mockUseSystemCapabilities(),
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
  })

  afterEach(() => {
    delete (window as unknown as { __OHLAO_DESKTOP_FRAMELESS__?: boolean }).__OHLAO_DESKTOP_FRAMELESS__
    window.sessionStorage.clear()
    window.history.replaceState({}, "", "/")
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
})
