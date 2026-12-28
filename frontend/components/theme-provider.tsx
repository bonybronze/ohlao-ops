import * as React from 'react'
import {
  ThemeProvider as NextThemesProvider,
  useTheme,
  type ThemeProviderProps,
} from 'next-themes'
import {
  ALL_FONTS,
  ALL_PALETTES,
  DEFAULT_DESIGNS,
  resolveThemePack,
} from '@ai-design-system/tokens/appearance-presets'
import { withThemeTransition } from '@/lib/theme-transition'
import { safeStorageGet, safeStorageSet } from '@/lib/utils'

/**
 * 主题系统层级：
 *
 * 用户层（外观面板只暴露这些）：
 *   1. 主题包 pack —— 唯一风格入口，一次选定整套风格
 *   2. 浅/深 mode —— next-themes 独立开关
 *   3. 字号 / 密度 —— 可读性开关，不属于风格
 *
 * 内部层（全部由主题包派生，不再单独可选）：
 *   design（几何/材质）· palette（配色含点缀色）· font / headingFont
 *   · material · decoration · buttonFeel · motion
 *
 * 旧版把 design/palette/font 也做成独立开关，与主题包互相覆盖
 * （选了波普包再改点缀色、字体不跟包走等），现已删除这些入口；
 * 旧存储若与已选主题包冲突，以主题包为准迁移。
 */
export type DesignPreset =
  | 'base'
  | 'ios'
  | 'material'
  | 'glass'
  | 'geist'
  | 'carbon'
  | 'atelier'
  | 'astryx'
  | 'brutal'
  | 'nexus'
  | 'bento'
  | 'obsidian'
  | 'liquid-glass'
  | 'soft'
  | 'industrial'
export type PalettePreset = string
export type DensityPreset = 'comfortable' | 'compact'
export type GlassVariantPreset = 'clear' | 'regular' | 'tinted'
export type FontPreset =
  | 'geist'
  | 'system'
  | 'manrope'
  | 'noto-sans'
  | 'noto-serif'
  | 'wenkai'
  | 'space-grotesk'
  | 'fraunces'
  | 'plex-mono'
  | 'editorial'
  | 'mono'
export type FontSizePreset = number

export const MIN_FONT_SIZE = 13
export const MAX_FONT_SIZE = 19
export const DEFAULT_FONT_SIZE = 16

export const DEFAULT_PACK_PRESET = 'liquid'
const DEFAULT_PACK = resolveThemePack(DEFAULT_PACK_PRESET)
export const DEFAULT_DESIGN_PRESET: DesignPreset = (DEFAULT_PACK?.design as DesignPreset) ?? 'ios'
export const DEFAULT_PALETTE_PRESET: PalettePreset = DEFAULT_PACK?.palette ?? 'ios'
export const DEFAULT_FONT_PRESET: FontPreset = (DEFAULT_PACK?.font as FontPreset) ?? 'system'
export const DEFAULT_HEADING_FONT_PRESET: FontPreset =
  (DEFAULT_PACK?.headingFont as FontPreset) ?? DEFAULT_FONT_PRESET
export const DEFAULT_FONT_SIZE_PRESET: FontSizePreset = DEFAULT_FONT_SIZE

const LEGACY_DESIGN_ALIASES: Readonly<Record<string, DesignPreset>> = {
  'liquid-glass': 'ios',
  soft: 'atelier',
  industrial: 'carbon',
}

const LEGACY_FONT_ALIASES: Readonly<Record<string, FontPreset>> = {
  editorial: 'noto-serif',
  mono: 'plex-mono',
}

const CANONICAL_DESIGNS = new Set<string>(DEFAULT_DESIGNS.map((d) => d.value))
const CANONICAL_PALETTES = new Set<string>(ALL_PALETTES.map((p) => p.value))
const CANONICAL_FONTS = new Set<string>(ALL_FONTS.map((f) => f.value))

export function normalizeDesignPreset(raw: string | null | undefined): DesignPreset {
  if (!raw) return DEFAULT_DESIGN_PRESET
  if (raw in LEGACY_DESIGN_ALIASES) return LEGACY_DESIGN_ALIASES[raw]
  if (CANONICAL_DESIGNS.has(raw)) return raw as DesignPreset
  return DEFAULT_DESIGN_PRESET
}

export function normalizePalettePreset(raw: string | null | undefined): PalettePreset {
  if (raw && CANONICAL_PALETTES.has(raw)) return raw
  return DEFAULT_PALETTE_PRESET
}

export function normalizeFontPreset(raw: string | null | undefined): FontPreset {
  if (!raw) return DEFAULT_FONT_PRESET
  if (raw in LEGACY_FONT_ALIASES) return LEGACY_FONT_ALIASES[raw]
  if (CANONICAL_FONTS.has(raw)) return raw as FontPreset
  return DEFAULT_FONT_PRESET
}

export const DENSITY_PRESETS: Array<{ value: DensityPreset; label: string }> = [
  { value: 'comfortable', label: '舒适（默认）' },
  { value: 'compact', label: '紧凑（高密度）' },
]

export const FONT_SIZE_STOPS: Array<{ value: number; label: string }> = [
  { value: 14, label: '较小' },
  { value: 16, label: '标准' },
  { value: 17, label: '偏大' },
  { value: 18, label: '大号' },
]

function normalizeFontSize(input: unknown): number {
  if (typeof input === 'number' && Number.isFinite(input)) {
    return Math.max(MIN_FONT_SIZE, Math.min(MAX_FONT_SIZE, Math.round(input)))
  }
  if (typeof input === 'string') {
    if (input === 'sm') return 14
    if (input === 'md') return 16
    if (input === 'lg') return 17
    if (input === 'xl') return 18
    const parsed = Number(input)
    if (Number.isFinite(parsed)) {
      return Math.max(MIN_FONT_SIZE, Math.min(MAX_FONT_SIZE, Math.round(parsed)))
    }
  }
  return DEFAULT_FONT_SIZE
}

const DESIGN_STORAGE_KEY = 'ohlao_ops_ui_design_v1'
const PALETTE_STORAGE_KEY = 'ohlao_ops_ui_palette_v1'
const PACK_STORAGE_KEY = 'ohlao_ops_ui_pack_v1'
const DENSITY_STORAGE_KEY = 'ohlao_ops_ui_density_v1'
const FONT_STORAGE_KEY = 'ohlao_ops_ui_font_v1'
const HEADING_FONT_STORAGE_KEY = 'ohlao_ops_ui_heading_font_v1'
const FONT_SIZE_STORAGE_KEY = 'ohlao_ops_ui_font_size_v1'
const GLASS_VARIANT_STORAGE_KEY = 'ohlao_ops_ui_glass_variant_v1'
const TRANSPARENCY_STORAGE_KEY = 'ohlao_ops_ui_transparency_v1'

function normalizeGlassVariant(raw: string | null | undefined): GlassVariantPreset {
  if (raw === 'clear' || raw === 'regular' || raw === 'tinted') return raw
  return 'clear'
}

function normalizeTransparency(raw: unknown): number {
  const n = Number(raw)
  if (!Number.isFinite(n)) return 86
  return Math.max(0, Math.min(100, Math.round(n)))
}

/** 主题包派生的整套风格（内部层），由 applyAppearanceBundle 一次写入。 */
export interface AppearanceStyle {
  design: DesignPreset
  palette: PalettePreset
  pack?: string
  font: FontPreset
  headingFont: FontPreset
  material: string
  decoration: string
  buttonFeel: string
  motion: string
}

export interface AppearanceBundleInput {
  design: DesignPreset
  palette: PalettePreset
  pack?: string
  font?: string
  headingFont?: string
  material?: string
  glassVariant?: GlassVariantPreset
  transparency?: number
  decoration?: string
  buttonFeel?: string
  motion?: string
}

interface DesignContextValue extends AppearanceStyle {
  density: DensityPreset
  fontSize: FontSizePreset
  glassVariant: GlassVariantPreset
  transparency: number
  setDensity: (next: DensityPreset) => void
  setFontSize: (next: FontSizePreset) => void
  setGlassVariant: (next: GlassVariantPreset) => void
  setTransparency: (next: number) => void
  applyAppearanceBundle: (bundle: AppearanceBundleInput) => void
  resetAppearance: () => void
}

function styleFromPack(packId: string): AppearanceStyle | undefined {
  const pack = resolveThemePack(packId)
  if (!pack) return undefined
  return {
    design: normalizeDesignPreset(pack.design),
    palette: normalizePalettePreset(pack.palette),
    pack: pack.id,
    font: normalizeFontPreset(pack.font),
    headingFont: normalizeFontPreset(pack.headingFont ?? pack.font),
    material: pack.material ?? 'solid',
    decoration: pack.decoration ?? 'none',
    buttonFeel: pack.buttonFeel ?? 'standard',
    motion: pack.motion ?? 'standard',
  }
}

const DEFAULT_STYLE: AppearanceStyle = styleFromPack(DEFAULT_PACK_PRESET) ?? {
  design: DEFAULT_DESIGN_PRESET,
  palette: DEFAULT_PALETTE_PRESET,
  pack: DEFAULT_PACK_PRESET,
  font: DEFAULT_FONT_PRESET,
  headingFont: DEFAULT_HEADING_FONT_PRESET,
  material: 'liquid',
  decoration: 'gradient',
  buttonFeel: 'standard',
  motion: 'soft',
}

const DesignPreferencesContext = React.createContext<DesignContextValue>({
  ...DEFAULT_STYLE,
  density: 'comfortable',
  fontSize: DEFAULT_FONT_SIZE_PRESET,
  glassVariant: 'clear',
  transparency: 86,
  setDensity: () => {},
  setFontSize: () => {},
  setGlassVariant: () => {},
  setTransparency: () => {},
  applyAppearanceBundle: () => {},
  resetAppearance: () => {},
})

function readStoredStyle(): AppearanceStyle {
  const storedPack = safeStorageGet(PACK_STORAGE_KEY)
  const storedDesign = safeStorageGet(DESIGN_STORAGE_KEY)
  const storedPalette = safeStorageGet(PALETTE_STORAGE_KEY)
  // 已选主题包时整套风格以包为准：旧版独立改过的点缀色/字体/设计
  // 与包冲突的部分在此迁移丢弃，不再混搭。
  if (storedPack && storedPack.trim() !== '') {
    const fromPack = styleFromPack(storedPack.trim())
    if (fromPack) return fromPack
  }
  if (!storedDesign && !storedPalette) return DEFAULT_STYLE
  // 无主题包的旧存储（只选过设计/调色）：保留其 design/palette/font，
  // 其余风格维度按默认包补齐，下次选主题包即整套切换。
  const design = normalizeDesignPreset(storedDesign)
  return {
    ...DEFAULT_STYLE,
    design,
    palette: normalizePalettePreset(storedPalette),
    pack: undefined,
    font: normalizeFontPreset(safeStorageGet(FONT_STORAGE_KEY)),
    headingFont: normalizeFontPreset(
      safeStorageGet(HEADING_FONT_STORAGE_KEY) ?? safeStorageGet(FONT_STORAGE_KEY),
    ),
    material: design === 'ios' ? 'liquid' : design === 'glass' ? 'glass' : 'solid',
    decoration: 'none',
    buttonFeel: 'standard',
    motion: 'standard',
  }
}

function readStoredDensity(): DensityPreset {
  const raw = safeStorageGet(DENSITY_STORAGE_KEY)
  if (raw === 'comfortable' || raw === 'compact') return raw
  return 'comfortable'
}

function readStoredFontSize(): FontSizePreset {
  const raw = safeStorageGet(FONT_SIZE_STORAGE_KEY)
  if (raw != null && raw.trim() !== '') {
    return normalizeFontSize(raw)
  }
  if (readStoredDensity() === 'compact') return 14
  return DEFAULT_FONT_SIZE_PRESET
}

function persistStyle(style: AppearanceStyle) {
  safeStorageSet(DESIGN_STORAGE_KEY, style.design)
  safeStorageSet(PALETTE_STORAGE_KEY, style.palette)
  safeStorageSet(PACK_STORAGE_KEY, style.pack ?? '')
  safeStorageSet(FONT_STORAGE_KEY, style.font)
  safeStorageSet(HEADING_FONT_STORAGE_KEY, style.headingFont)
}

export function ThemeProvider({ children, ...props }: ThemeProviderProps) {
  const [style, setStyleState] = React.useState<AppearanceStyle>(readStoredStyle)
  const [density, setDensityState] = React.useState<DensityPreset>(readStoredDensity)
  const [fontSize, setFontSizeState] = React.useState<FontSizePreset>(readStoredFontSize)
  const [glassVariant, setGlassVariantState] = React.useState<GlassVariantPreset>(() =>
    normalizeGlassVariant(safeStorageGet(GLASS_VARIANT_STORAGE_KEY)),
  )
  const [transparency, setTransparencyState] = React.useState<number>(() =>
    normalizeTransparency(safeStorageGet(TRANSPARENCY_STORAGE_KEY) ?? 86),
  )

  const setDensity = React.useCallback((next: DensityPreset) => {
    withThemeTransition(() => setDensityState(next))
    safeStorageSet(DENSITY_STORAGE_KEY, next)
  }, [])

  const setFontSize = React.useCallback((next: FontSizePreset) => {
    const safe = normalizeFontSize(next)
    setFontSizeState(safe)
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(safe))
  }, [])

  const setGlassVariant = React.useCallback((next: GlassVariantPreset) => {
    const safe = normalizeGlassVariant(next)
    setGlassVariantState(safe)
    safeStorageSet(GLASS_VARIANT_STORAGE_KEY, safe)
  }, [])

  const setTransparency = React.useCallback((next: number) => {
    const safe = normalizeTransparency(next)
    setTransparencyState(safe)
    safeStorageSet(TRANSPARENCY_STORAGE_KEY, String(safe))
  }, [])

  const applyAppearanceBundle = React.useCallback((bundle: AppearanceBundleInput) => {
    // 主题包是唯一风格入口：能解析出包时整套以包为准，
    // 解析不出（旧调用只给 design/palette）时用入参字段补齐。
    const fromPack = bundle.pack ? styleFromPack(bundle.pack) : undefined
    const next: AppearanceStyle = fromPack ?? {
      design: normalizeDesignPreset(bundle.design),
      palette: normalizePalettePreset(bundle.palette),
      pack: bundle.pack || undefined,
      font: normalizeFontPreset(bundle.font),
      headingFont: normalizeFontPreset(bundle.headingFont ?? bundle.font),
      material: bundle.material ?? 'solid',
      decoration: bundle.decoration ?? 'none',
      buttonFeel: bundle.buttonFeel ?? 'standard',
      motion: bundle.motion ?? 'standard',
    }
    setStyleState(next)
    persistStyle(next)
    if (bundle.glassVariant) {
      const gv = normalizeGlassVariant(bundle.glassVariant)
      setGlassVariantState(gv)
      safeStorageSet(GLASS_VARIANT_STORAGE_KEY, gv)
    }
    if (bundle.transparency !== undefined && Number.isFinite(bundle.transparency)) {
      const tr = normalizeTransparency(bundle.transparency)
      setTransparencyState(tr)
      safeStorageSet(TRANSPARENCY_STORAGE_KEY, String(tr))
    }
  }, [])

  const resetAppearance = React.useCallback(() => {
    withThemeTransition(() => {
      setStyleState(DEFAULT_STYLE)
      setDensityState('comfortable')
      setFontSizeState(DEFAULT_FONT_SIZE_PRESET)
      setGlassVariantState('clear')
      setTransparencyState(86)
    })
    persistStyle(DEFAULT_STYLE)
    safeStorageSet(DENSITY_STORAGE_KEY, 'comfortable')
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(DEFAULT_FONT_SIZE_PRESET))
    safeStorageSet(GLASS_VARIANT_STORAGE_KEY, 'clear')
    safeStorageSet(TRANSPARENCY_STORAGE_KEY, '86')
  }, [])

  const value = React.useMemo(
    () => ({
      ...style,
      density,
      fontSize,
      glassVariant,
      transparency,
      setDensity,
      setFontSize,
      setGlassVariant,
      setTransparency,
      applyAppearanceBundle,
      resetAppearance,
    }),
    [
      style,
      density,
      fontSize,
      glassVariant,
      transparency,
      setDensity,
      setFontSize,
      setGlassVariant,
      setTransparency,
      applyAppearanceBundle,
      resetAppearance,
    ],
  )

  return (
    <NextThemesProvider {...props}>
      <DesignPreferencesContext.Provider value={value}>
        <ThemeTokens style={style} density={density} fontSize={fontSize} glassVariant={glassVariant} transparency={transparency} />
        {children}
      </DesignPreferencesContext.Provider>
    </NextThemesProvider>
  )
}

export function useDesignPreferences() {
  return React.useContext(DesignPreferencesContext)
}

function ThemeTokens({
  style,
  density,
  fontSize,
  glassVariant,
  transparency,
}: {
  style: AppearanceStyle
  density: DensityPreset
  fontSize: FontSizePreset
  glassVariant: GlassVariantPreset
  transparency: number
}) {
  const { resolvedTheme } = useTheme()
  React.useLayoutEffect(() => {
    const root = document.documentElement
    root.classList.add('ui-theme')
    root.dataset.uiUnifiedControls = 'true'
    root.dataset.uiMode = resolvedTheme === 'dark' ? 'dark' : 'light'
    root.dataset.uiDesign = style.design
    root.dataset.uiMaterial = style.material
    root.dataset.uiGlass = glassVariant
    root.dataset.uiGlassVariant = glassVariant
    const frost = Math.max(0, Math.min(100, 100 - transparency))
    root.style.setProperty('--ui-glass-tint', `${frost}%`)
    root.style.setProperty('--ui-glass-frost', String(frost / 100))
    if (style.design === 'ios' || style.design === 'glass' || style.design === 'obsidian' || style.material === 'liquid' || style.material === 'glass' || style.material === 'frosted') {
      root.dataset.uiForceGlass = 'true'
    } else {
      delete root.dataset.uiForceGlass
    }
    root.dataset.uiPalette = style.palette
    if (style.pack) {
      root.dataset.uiPack = style.pack
    } else {
      delete root.dataset.uiPack
    }
    root.dataset.uiFont = style.font
    root.dataset.uiHeadingFont = style.headingFont
    root.dataset.uiDecoration = style.decoration
    root.dataset.uiButtonFeel = style.buttonFeel
    root.dataset.uiMotion = style.motion
    root.dataset.uiFontSize = String(fontSize)
    root.style.setProperty('--ops-root-font-size', `${fontSize}px`)
    root.dataset.uiDensity = density
  }, [resolvedTheme, style, density, fontSize, glassVariant, transparency])

  React.useEffect(() => {
    const root = document.documentElement
    root.dataset.uiScrollbarAutohide = 'true'
    const timers = new Map<HTMLElement, { timer: number; lastAt: number }>()
    const SCROLL_IDLE_MS = 850

    const scheduleIdleCleanup = (target: HTMLElement) => {
      const state = timers.get(target)
      if (!state) return
      const elapsed = Date.now() - state.lastAt
      const remain = SCROLL_IDLE_MS - elapsed
      if (remain > 16) {
        state.timer = window.setTimeout(() => scheduleIdleCleanup(target), remain)
        return
      }
      if (target.dataset.uiScrolling === 'true') {
        delete target.dataset.uiScrolling
      }
      timers.delete(target)
    }

    let rafId = 0
    const pendingTargets = new Set<HTMLElement>()
    const flushScrollTargets = () => {
      rafId = 0
      const now = Date.now()
      for (const target of pendingTargets) {
        if (target.dataset.uiScrolling !== 'true') {
          target.dataset.uiScrolling = 'true'
        }
        const existing = timers.get(target)
        if (existing) {
          existing.lastAt = now
        } else {
          const timer = window.setTimeout(() => scheduleIdleCleanup(target), SCROLL_IDLE_MS)
          timers.set(target, { timer, lastAt: now })
        }
      }
      pendingTargets.clear()
    }

    const onScroll = (event: Event) => {
      const target =
        event.target === document || event.target === window
          ? document.documentElement
          : event.target instanceof HTMLElement
            ? event.target
            : null
      if (!target) return
      if (target.dataset.uiScrolling !== 'true') {
        target.dataset.uiScrolling = 'true'
      }
      pendingTargets.add(target)
      if (rafId === 0) {
        rafId = window.requestAnimationFrame(flushScrollTargets)
      }
    }

    window.addEventListener('scroll', onScroll, { capture: true, passive: true })
    return () => {
      window.removeEventListener('scroll', onScroll, { capture: true })
      if (rafId !== 0) {
        window.cancelAnimationFrame(rafId)
      }
      pendingTargets.clear()
      for (const [node, state] of timers.entries()) {
        window.clearTimeout(state.timer)
        delete node.dataset.uiScrolling
      }
      timers.clear()
      delete root.dataset.uiScrollbarAutohide
    }
  }, [])

  return null
}
