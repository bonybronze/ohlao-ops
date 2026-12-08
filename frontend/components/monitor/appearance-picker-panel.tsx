import { useEffect, useRef, useState } from "react"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import { UiAppearancePicker } from "@ai-design-system/react/core"
import { withThemeTransition } from "@/lib/theme-transition"
import {
  DEFAULT_FONT_SIZE,
  DENSITY_PRESETS,
  DESIGN_PRESETS,
  FONT_PRESETS,
  FONT_SIZE_STOPS,
  MAX_FONT_SIZE,
  MIN_FONT_SIZE,
  PALETTE_PRESETS,
  THEME_BUNDLES,
  useDesignPreferences,
  type DensityPreset,
  type DesignPreset,
  type FontPreset,
  type PalettePreset,
} from "@/components/theme-provider"

/**
 * 懒加载的外观设置面板：仅在用户点击打开“外观与主题”浮层后按需加载 @ai-design-system/react/core，
 * 避免首屏预加载 vendor-design-system chunk。
 */
export default function AppearancePickerPanel() {
  const { resolvedTheme, setTheme } = useTheme()
  const {
    design,
    palette,
    density,
    font,
    fontSize,
    setDesign,
    setPalette,
    setDensity,
    setFont,
    setFontSize,
    applyAppearanceBundle,
    resetAppearance,
  } = useDesignPreferences()
  const [mounted, setMounted] = useState(false)
  const containerRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setMounted(true)
  }, [])

  // 异步懒加载挂载完成后，如果焦点尚在弹层外或落于空白容器上，自动聚焦至当前激活的分组 Tab。
  useEffect(() => {
    const host = containerRef.current
    if (!host) return
    const active = document.activeElement
    const insidePanel = Boolean(active && host.contains(active))
    if (insidePanel) return
    const firstTarget =
      host.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]') ??
      host.querySelector<HTMLElement>("button, input, [tabindex]:not([tabindex='-1'])")
    firstTarget?.focus()
  }, [])

  return (
    <div ref={containerRef}>
      <UiAppearancePicker
        inline
        mode={mounted && resolvedTheme === "dark" ? "dark" : "light"}
        design={design}
        palette={palette}
        font={font}
        fontSize={fontSize}
        density={density}
        bundles={THEME_BUNDLES}
        designs={DESIGN_PRESETS}
        palettes={PALETTE_PRESETS}
        fonts={FONT_PRESETS}
        densities={DENSITY_PRESETS}
        fontSizeStops={FONT_SIZE_STOPS}
        minFontSize={MIN_FONT_SIZE}
        maxFontSize={MAX_FONT_SIZE}
        defaultFontSize={DEFAULT_FONT_SIZE}
        title="外观设置"
        label="外观与主题"
        className="max-h-[min(84vh,620px)] w-[min(376px,calc(100vw-16px))] shadow-[var(--ui-overlay-shadow)]"
        onModeChange={(nextMode) => {
          withThemeTransition(() => setTheme(nextMode))
        }}
        onBundleSelect={(bundle) => {
          withThemeTransition(() => {
            if (applyAppearanceBundle) {
              applyAppearanceBundle({
                design: bundle.design as DesignPreset,
                palette: bundle.palette as PalettePreset,
              })
            } else {
              setDesign(bundle.design as DesignPreset)
              setPalette(bundle.palette as PalettePreset)
            }
            setTheme(bundle.mode)
          })
        }}
        onDesignChange={(next) => setDesign(next as DesignPreset)}
        onPaletteChange={(next) => setPalette(next as PalettePreset)}
        onFontChange={(next) => setFont(next as FontPreset)}
        onFontSizeChange={(next) => setFontSize(next)}
        onDensityChange={(next) => setDensity(next as DensityPreset)}
        onReset={() => {
          const prev = {
            mode: resolvedTheme === "dark" ? "dark" : "light",
            design,
            palette,
            font,
            fontSize,
            density,
          }
          resetAppearance()
          setTheme("light")
          toast.success("已恢复默认外观设置", {
            duration: 5200,
            action: {
              label: "撤销",
              onClick: () => {
                withThemeTransition(() => {
                  if (applyAppearanceBundle) {
                    applyAppearanceBundle({ design: prev.design, palette: prev.palette })
                  } else {
                    setDesign(prev.design)
                    setPalette(prev.palette)
                  }
                  setFont(prev.font)
                  setFontSize(prev.fontSize)
                  setDensity(prev.density)
                  setTheme(prev.mode)
                })
              },
            },
          })
        }}
      />
    </div>
  )
}
