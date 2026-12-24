"use client"

/**
 * 液态玻璃试点接入层（懒加载 chunk，默认不下载）。
 * 引擎与控件来自 bilalgursen/liquid-glass（MIT，见 components/liquid-glass/README.md）。
 * 只在用户打开「外观与主题 → 液态玻璃（试点）」后挂载；CSS 玻璃仍是默认。
 */
import { useEffect, useState, type ReactNode } from "react"
import { useLocation, useNavigate } from "react-router-dom"
import { ArrowUp, ChartNoAxesCombined, Gauge, Layers, Settings } from "lucide-react"
import { GlassButton } from "@/components/liquid-glass/glass-button"
import { GlassTabBar } from "@/components/liquid-glass/glass-tab-bar"
import { GlassTabs } from "@/components/liquid-glass/glass-tabs"

export interface LiquidSegmentedOption<T extends string = string> {
  value: T
  label: ReactNode
  icon?: ReactNode
}

export function LiquidSegmented<T extends string = string>({
  value,
  onValueChange,
  options,
  ariaLabel,
  className,
}: {
  value: T
  onValueChange: (value: T) => void
  options: ReadonlyArray<LiquidSegmentedOption<T>>
  ariaLabel?: string
  className?: string
}) {
  return (
    <GlassTabs<T>
      aria-label={ariaLabel ?? "分段选择"}
      value={value}
      onValueChange={onValueChange}
      size="sm"
      className={className}
      options={options.map((option) => ({
        value: option.value,
        label: option.label,
        icon: option.icon,
        "aria-label": typeof option.label === "string" ? option.label : undefined,
      }))}
    />
  )
}

const MOBILE_TABS = [
  { value: "/", label: "工作台", icon: <Gauge aria-hidden="true" /> },
  { value: "/analysis", label: "经营", icon: <ChartNoAxesCombined aria-hidden="true" /> },
  { value: "/pools", label: "号池", icon: <Layers aria-hidden="true" /> },
  { value: "/settings", label: "设置", icon: <Settings aria-hidden="true" /> },
] as const

function mobileTabValue(pathname: string): (typeof MOBILE_TABS)[number]["value"] {
  if (pathname.startsWith("/analysis")) return "/analysis"
  if (pathname.startsWith("/pools")) return "/pools"
  if (pathname.startsWith("/settings")) return "/settings"
  return "/"
}

/** 移动端浮动液态玻璃底栏（仅试点开启时出现，桌面端隐藏）。 */
export function LiquidMobileTabBar() {
  const location = useLocation()
  const navigate = useNavigate()
  // 桌面端不挂载：隐藏的玻璃面也会跑引擎快照，白耗帧率。
  const [isMobile, setIsMobile] = useState(
    () => typeof window !== "undefined" && window.matchMedia("(max-width: 767px)").matches,
  )
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 767px)")
    const onChange = () => setIsMobile(mq.matches)
    mq.addEventListener("change", onChange)
    return () => mq.removeEventListener("change", onChange)
  }, [])
  if (!isMobile) return null
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-[calc(0.75rem+env(safe-area-inset-bottom,0px))] z-30 flex justify-center px-4 md:hidden">
      <GlassTabBar
        aria-label="主要页面"
        value={mobileTabValue(location.pathname)}
        onValueChange={(next) => navigate(next)}
        items={MOBILE_TABS}
        className="pointer-events-auto max-w-full"
      />
    </div>
  )
}

export function LiquidBackToTopButton({ onClick }: { onClick: () => void }) {
  return (
    <GlassButton
      size="sm"
      onClick={onClick}
      aria-label="回到顶部"
      title="回到顶部"
      className="fixed right-2.5 bottom-[calc(4.75rem+env(safe-area-inset-bottom,0px))] z-20 h-9 w-9 px-0 md:bottom-[calc(0.75rem+env(safe-area-inset-bottom,0px))]"
    >
      <ArrowUp className="size-4" aria-hidden="true" />
    </GlassButton>
  )
}
