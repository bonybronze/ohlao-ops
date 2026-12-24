import { useEffect, useRef, useState } from "react"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import { UiAppearancePicker } from "@ai-design-system/react/core"
import { withThemeTransition } from "@/lib/theme-transition"
import { setLiquidGlassEnabled, useLiquidGlassEnabled } from "@/lib/liquid-glass-preference"
import { BASE_SURFACE_OPTIONS, setBaseSurface, useBaseSurface } from "@/lib/base-surface-preference"
import { Switch } from "@/components/ui/switch"
import {
  DEFAULT_FONT_SIZE,
  DENSITY_PRESETS,
  FONT_SIZE_STOPS,
  MAX_FONT_SIZE,
  MIN_FONT_SIZE,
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
    pack,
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
  const liquidGlass = useLiquidGlassEnabled()
  const baseSurface = useBaseSurface()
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
        font={font}
        fontSize={fontSize}
        density={density}
        densities={DENSITY_PRESETS}
        fontSizeStops={FONT_SIZE_STOPS}
        minFontSize={MIN_FONT_SIZE}
        maxFontSize={MAX_FONT_SIZE}
        defaultFontSize={DEFAULT_FONT_SIZE}
        title="外观设置"
        label="外观与主题"
        className="ops-appearance-picker max-h-[min(84vh,620px)] w-[min(376px,calc(100vw-16px))] shadow-[var(--ui-overlay-shadow)]"
        onBundleSelect={(bundle) => {
          withThemeTransition(() => {
            if (applyAppearanceBundle) {
              applyAppearanceBundle({
                design: bundle.design as DesignPreset,
                palette: bundle.palette as PalettePreset,
                pack: bundle.packId ?? bundle.id,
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
            design,
            palette,
            font,
            fontSize,
            density,
          }
          resetAppearance()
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
                })
              },
            },
          })
        }}
      />
      <div className="mt-2 flex items-center justify-between gap-3 rounded-[min(var(--ui-radius),12px)] border border-border/70 bg-card/85 px-3.5 py-3 shadow-[var(--ui-overlay-shadow)] backdrop-blur-md">
        <div className="min-w-0">
          <p className="text-xs font-semibold text-foreground">液态玻璃（试点）</p>
          <p className="mt-0.5 text-[0.6875rem] leading-relaxed text-muted-foreground">
            分段选择、移动端底栏与回到顶部改用真折射玻璃；默认关，CSS 玻璃不变。
          </p>
        </div>
        <Switch
          checked={liquidGlass}
          onCheckedChange={(checked) => setLiquidGlassEnabled(Boolean(checked))}
          aria-label="液态玻璃试点开关"
        />
      </div>
      <div className="mt-2 rounded-[min(var(--ui-radius),12px)] border border-border/70 bg-card/85 px-3.5 py-3 shadow-[var(--ui-overlay-shadow)] backdrop-blur-md">
        <p className="text-xs font-semibold text-foreground">底色三版</p>
        <p className="mt-0.5 text-[0.6875rem] leading-relaxed text-muted-foreground">
          顶栏玻璃胶囊浮起、面板不透明；C 为 CSS mesh+噪点（Paper Shaders 可选试点，未引入）。
        </p>
        <div className="mt-2.5 grid grid-cols-3 gap-1.5" role="group" aria-label="底色三版切换">
          {BASE_SURFACE_OPTIONS.map((opt) => (
            <button
              key={opt.id}
              type="button"
              aria-pressed={baseSurface === opt.id}
              title={opt.hint}
              onClick={() => setBaseSurface(opt.id)}
              className={`ops-base-swatch ops-base-swatch-${opt.id} rounded-lg border px-2 py-2 text-left text-[0.6875rem] font-medium leading-tight transition ${
                baseSurface === opt.id
                  ? "border-foreground/35 text-foreground shadow-sm"
                  : "border-border/60 text-muted-foreground hover:text-foreground"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>
    </div>
  )
}
