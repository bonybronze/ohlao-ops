import { useCallback, useMemo, type CSSProperties } from "react"
import { useLocation, useNavigate } from "react-router-dom"
import {
  UiBottomNav,
  type BottomNavItem,
  type BottomNavVariant,
} from "@ai-design-system/react/core"
import { useDesignPreferences } from "@/components/theme-provider"
import { useSidebar } from "@/components/ui/sidebar"
import { workspaceRouteAvailable, workspaceSection } from "@/lib/ops-navigation"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"

export const MOBILE_MORE_ITEM_ID = "__more__"

export function resolveMobileBottomNavVariant({
  design,
  pack,
  palette,
}: {
  design: string
  pack?: string
  palette: string
}): BottomNavVariant {
  if (design === "ios") return "frosted-lens"
  if (pack === "frost-gold" || palette === "black-gold") return "spotlight"
  if (design === "obsidian") return "notch-island"
  if (design === "astryx" || design === "bento" || design === "atelier") return "expand-pill"
  return "elastic-line"
}

export function buildMobileBottomNavItems(
  isMainInstance: boolean,
  showOverview: boolean,
): BottomNavItem[] {
  const items: BottomNavItem[] = []

  if (workspaceRouteAvailable("/", isMainInstance, showOverview)) {
    items.push({ id: "/", label: "工作台", icon: "home" })
  }

  if (workspaceRouteAvailable("/runtime", isMainInstance, showOverview)) {
    items.push({ id: "/runtime", label: "监控", icon: "activity" })
  } else if (workspaceRouteAvailable("/overview", isMainInstance, showOverview)) {
    items.push({ id: "/overview", label: "总览", icon: "chart" })
  }

  if (workspaceRouteAvailable("/channels", isMainInstance, showOverview)) {
    items.push({ id: "/channels", label: "渠道", icon: "layers" })
  }

  if (workspaceRouteAvailable("/analysis", isMainInstance, showOverview)) {
    items.push({ id: "/analysis", label: "经营", icon: "chart" })
  } else if (workspaceRouteAvailable("/scheduler", isMainInstance, showOverview)) {
    items.push({ id: "/scheduler", label: "运营", icon: "bot" })
  }

  items.push({ id: MOBILE_MORE_ITEM_ID, label: "更多", icon: "grid" })
  return items
}

export function MobileKineticBottomNav() {
  const location = useLocation()
  const navigate = useNavigate()
  const { openMobile, setOpenMobile } = useSidebar()
  const { design, pack, palette } = useDesignPreferences()
  const { isMainInstance, showOverview } = useOpsWorkspace()

  const variant = useMemo(
    () => resolveMobileBottomNavVariant({ design, pack, palette }),
    [design, pack, palette],
  )

  const items = useMemo(
    () => buildMobileBottomNavItems(isMainInstance, showOverview),
    [isMainInstance, showOverview],
  )

  const currentSection = workspaceSection(location.pathname, location.search)

  const activeValue = useMemo(() => {
    if (openMobile) return MOBILE_MORE_ITEM_ID
    return items.some((item) => item.id === currentSection)
      ? currentSection
      : MOBILE_MORE_ITEM_ID
  }, [currentSection, items, openMobile])

  const handleValueChange = useCallback(
    (nextId: string) => {
      if (nextId === MOBILE_MORE_ITEM_ID) {
        setOpenMobile(!openMobile)
        return
      }
      if (openMobile) {
        setOpenMobile(false)
      }
      if (location.pathname !== nextId || location.search !== "") {
        navigate(nextId)
      }
    },
    [location.pathname, location.search, navigate, openMobile, setOpenMobile],
  )

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-40 px-3 pt-7 pb-[calc(0.5rem+env(safe-area-inset-bottom,0px))] md:hidden">
      <div
        aria-hidden="true"
        data-slot="mobile-bottom-nav-scrim"
        className="ui-bottom-nav-scrim"
        style={{ "--ui-bn-scrim-base": "var(--background)" } as CSSProperties}
      />
      <UiBottomNav
        value={activeValue}
        onValueChange={handleValueChange}
        items={items}
        variant={variant}
        label="移动端主导航"
        className="pointer-events-auto relative z-10 mx-auto max-w-md"
      />
    </div>
  )
}
