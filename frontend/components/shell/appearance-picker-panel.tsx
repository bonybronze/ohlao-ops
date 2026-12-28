import { useEffect, useRef, useState } from "react"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import { UiAppearancePicker } from "@ai-design-system/react/core"
import { withThemeTransition } from "@/lib/theme-transition"
import {
  DEFAULT_FONT_SIZE,
  DENSITY_PRESETS,
  FONT_SIZE_STOPS,
  MAX_FONT_SIZE,
  MIN_FONT_SIZE,
  useDesignPreferences,
  type DensityPreset,
  type DesignPreset,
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
    pack,
    density,
    font,
    fontSize,
    glassVariant,
    transparency,
    setDensity,
    setFontSize,
    setGlassVariant,
    setTransparency,
    applyAppearanceBundle,
    resetAppearance,
  } = useDesignPreferences()
  const [mounted, setMounted] = useState(false)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const mode: "light" | "dark" = mounted && resolvedTheme === "dark" ? "dark" : "light"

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
        hideMode
        adaptivePreview
        showMoreBundles
        showReset
        mode={mode}
        design={design}
        palette={palette}
        pack={pack}
        glassVariant={glassVariant}
        transparency={transparency}
        font={font}
        fontSize={fontSize}
        density={density}
        densities={DENSITY_PRESETS}
        palettes={[]}
        fonts={[]}
        fontSizeStops={FONT_SIZE_STOPS}
        minFontSize={MIN_FONT_SIZE}
        maxFontSize={MAX_FONT_SIZE}
        defaultFontSize={DEFAULT_FONT_SIZE}
        title="外观设置"
        label="外观与主题"
        className="ops-appearance-picker max-h-[min(84vh,620px)] w-[min(376px,calc(100vw-16px))] shadow-[var(--ui-overlay-shadow)]"
        onGlassVariantChange={(next) => setGlassVariant(next)}
        onTransparencyChange={(next) => setTransparency(next)}
        onBundleSelect={(bundle) => {
          withThemeTransition(() => {
            // 主题包是唯一风格入口：设计/配色（含点缀色）/字体/材质/
            // 装饰/按钮手感/动效整套由包派生，不再单独选择。
            applyAppearanceBundle({
              design: bundle.design as DesignPreset,
              palette: bundle.palette as PalettePreset,
              pack: bundle.packId ?? bundle.id,
              font: bundle.font,
              headingFont: bundle.headingFont,
              material: bundle.material,
              glassVariant: bundle.glassVariant,
              transparency: bundle.transparency,
              decoration: bundle.decoration,
              buttonFeel: bundle.buttonFeel,
              motion: bundle.motion,
            })
            setTheme(bundle.mode)
          })
        }}
        onFontSizeChange={(next) => setFontSize(next)}
        onDensityChange={(next) => setDensity(next as DensityPreset)}
        onReset={() => {
          const prev = {
            design,
            palette,
            pack,
            font,
            fontSize,
            density,
            glassVariant,
            transparency,
          }
          resetAppearance()
          toast.success("已恢复默认外观设置", {
            duration: 5200,
            action: {
              label: "撤销",
              onClick: () => {
                withThemeTransition(() => {
                  applyAppearanceBundle({
                    design: prev.design,
                    palette: prev.palette,
                    pack: prev.pack,
                    font: prev.font,
                    glassVariant: prev.glassVariant,
                    transparency: prev.transparency,
                  })
                  setFontSize(prev.fontSize)
                  setDensity(prev.density)
                })
              },
            },
          })
        }}
      />
    </div>
  )
}
