import { fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, useLocation } from "react-router-dom"
import { beforeEach, describe, expect, it, vi } from "vitest"
import {
  MOBILE_MORE_ITEM_ID,
  MobileKineticBottomNav,
  buildMobileBottomNavItems,
  resolveMobileBottomNavVariant,
} from "@/components/mobile-bottom-nav"

let mockOpenMobile = false
const mockSetOpenMobile = vi.fn()
let mockPrefs: { design: string; pack?: string; palette: string } = {
  design: "ios",
  pack: "liquid",
  palette: "ios",
}
let mockWorkspace = { isMainInstance: true, showOverview: false }

vi.mock("@/components/ui/sidebar", () => ({
  useSidebar: () => ({
    openMobile: mockOpenMobile,
    setOpenMobile: mockSetOpenMobile,
  }),
}))

vi.mock("@/components/theme-provider", () => ({
  useDesignPreferences: () => mockPrefs,
}))

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => mockWorkspace,
}))

function LocationProbe() {
  const location = useLocation()
  return <output data-testid="location">{location.pathname}</output>
}

describe("MobileKineticBottomNav", () => {
  beforeEach(() => {
    mockOpenMobile = false
    mockSetOpenMobile.mockReset()
    mockPrefs = { design: "ios", pack: "liquid", palette: "ios" }
    mockWorkspace = { isMainInstance: true, showOverview: false }
  })

  it("maps active theme pack/design to matching kinetic UiBottomNav variants", () => {
    expect(resolveMobileBottomNavVariant({ design: "ios", pack: "liquid", palette: "ios" })).toBe("frosted-lens")
    expect(resolveMobileBottomNavVariant({ design: "glass", pack: "frost-gold", palette: "black-gold" })).toBe("spotlight")
    expect(resolveMobileBottomNavVariant({ design: "geist", pack: undefined, palette: "black-gold" })).toBe("spotlight")
    expect(resolveMobileBottomNavVariant({ design: "obsidian", pack: "obsidian", palette: "obsidian" })).toBe("notch-island")
    expect(resolveMobileBottomNavVariant({ design: "astryx", pack: "paper", palette: "vermilion" })).toBe("expand-pill")
    expect(resolveMobileBottomNavVariant({ design: "bento", pack: "bento", palette: "bento" })).toBe("expand-pill")
    expect(resolveMobileBottomNavVariant({ design: "atelier", pack: "atelier", palette: "atelier" })).toBe("expand-pill")
    expect(resolveMobileBottomNavVariant({ design: "geist", pack: "ink", palette: "neutral-black" })).toBe("elastic-line")
    expect(resolveMobileBottomNavVariant({ design: "carbon", pack: "carbon", palette: "carbon" })).toBe("elastic-line")
    expect(resolveMobileBottomNavVariant({ design: "brutal", pack: "brutal", palette: "brutal" })).toBe("elastic-line")
  })

  it("builds 4 primary tabs plus the more drawer trigger", () => {
    const items = buildMobileBottomNavItems(true, false)
    expect(items.map((item) => item.id)).toEqual(["/", "/runtime", "/channels", "/analysis", MOBILE_MORE_ITEM_ID])
  })

  it("highlights matching workspace sections, navigates on tap, and opens mobile drawer on 更多", () => {
    render(
      <MemoryRouter initialEntries={["/channels/models"]}>
        <LocationProbe />
        <MobileKineticBottomNav />
      </MemoryRouter>,
    )

    const nav = screen.getByRole("navigation", { name: "移动端主导航" })
    expect(nav).toHaveAttribute("data-variant", "frosted-lens")
    expect(nav).toHaveAttribute("data-kinetic", "true")
    expect(document.querySelector('[data-slot="mobile-bottom-nav-scrim"]')).toHaveClass("ui-bottom-nav-scrim")
    expect(screen.getByRole("button", { name: "渠道" })).toHaveAttribute("aria-current", "page")

    fireEvent.click(screen.getByRole("button", { name: "监控" }))
    expect(screen.getByTestId("location")).toHaveTextContent("/runtime")

    fireEvent.click(screen.getByRole("button", { name: "更多" }))
    expect(mockSetOpenMobile).toHaveBeenCalledWith(true)
  })

  it("highlights 更多 when on secondary routes outside primary tabs", () => {
    mockPrefs = { design: "glass", pack: "frost-gold", palette: "black-gold" }

    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <MobileKineticBottomNav />
      </MemoryRouter>,
    )

    const nav = screen.getByRole("navigation", { name: "移动端主导航" })
    expect(nav).toHaveAttribute("data-variant", "spotlight")
    expect(screen.getByRole("button", { name: "更多" })).toHaveAttribute("aria-current", "page")
  })
})
