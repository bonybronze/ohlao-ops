import * as React from 'react'
import {
  ThemeProvider as NextThemesProvider,
  useTheme,
  type ThemeProviderProps,
} from 'next-themes'
import {
  ALL_FONTS,
  ALL_PALETTES,
  DEFAULT_BUNDLES,
  DEFAULT_DESIGNS,
  DEFAULT_FONTS,
  DEFAULT_PALETTES,
  type AppearanceBundleOption,
} from '@ai-design-system/tokens/appearance-presets'
import { withThemeTransition } from '@/lib/theme-transition'
import { safeStorageGet, safeStorageSet } from '@/lib/utils'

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
export type FontPreset =
  | 'geist'
  | 'system'
  | 'manrope'
  | 'noto-sans'
  | 'noto-serif'
  | 'wenkai'
  | 'space-grotesk'
  | 'plex-mono'
  | 'editorial'
  | 'mono'
export type FontSizePreset = number

export const MIN_FONT_SIZE = 13
export const MAX_FONT_SIZE = 19
export const DEFAULT_FONT_SIZE = 16

export const DEFAULT_DESIGN_PRESET: DesignPreset = 'ios'
export const DEFAULT_PALETTE_PRESET: PalettePreset = 'ios'
export const DEFAULT_PACK_PRESET = 'liquid'
export const DEFAULT_FONT_PRESET: FontPreset = 'geist'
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

export type ThemeBundle = AppearanceBundleOption

export const THEME_BUNDLES: readonly AppearanceBundleOption[] = DEFAULT_BUNDLES

export const DESIGN_PRESETS: Array<{ value: DesignPreset; label: string; description: string }> =
  DEFAULT_DESIGNS.map((item) => ({
    value: item.value as DesignPreset,
    label: item.label.split('·')[0].trim().slice(0, 4),
    description: item.description ?? '',
  }))

export const FONT_PRESETS = DEFAULT_FONTS

export const PALETTE_PRESETS = DEFAULT_PALETTES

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

export const FONT_SIZE_PRESETS: Array<{
  value: FontSizePreset
  label: string
  shortLabel: string
  px: number
  description: string
}> = [
  { value: 14, label: '较小', shortLabel: '小 · 14px', px: 14, description: '更紧凑小号字，单屏容纳更多行' },
  { value: 16, label: '标准（默认）', shortLabel: '标准 · 16px', px: 16, description: '均衡清晰的默认工作台字号' },
  { value: 17, label: '偏大', shortLabel: '偏大 · 17px', px: 17, description: '日常阅读更轻松护眼' },
  { value: 18, label: '大号', shortLabel: '大号 · 18px', px: 18, description: '高可读性与大屏舒适字号' },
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
const FONT_SIZE_STORAGE_KEY = 'ohlao_ops_ui_font_size_v1'

interface DesignContextValue {
  design: DesignPreset
  palette: PalettePreset
  pack?: string
  density: DensityPreset
  font: FontPreset
  fontSize: FontSizePreset
  setDesign: (next: DesignPreset) => void
  setPalette: (next: PalettePreset) => void
  setDensity: (next: DensityPreset) => void
  setFont: (next: FontPreset) => void
  setFontSize: (next: FontSizePreset) => void
  applyAppearanceBundle: (bundle: { design: DesignPreset; palette: PalettePreset; pack?: string }) => void
  resetAppearance: () => void
}

const DesignPreferencesContext = React.createContext<DesignContextValue>({
  design: DEFAULT_DESIGN_PRESET,
  palette: DEFAULT_PALETTE_PRESET,
  pack: DEFAULT_PACK_PRESET,
  density: 'comfortable',
  font: DEFAULT_FONT_PRESET,
  fontSize: DEFAULT_FONT_SIZE_PRESET,
  setDesign: () => {},
  setPalette: () => {},
  setDensity: () => {},
  setFont: () => {},
  setFontSize: () => {},
  applyAppearanceBundle: () => {},
  resetAppearance: () => {},
})

function readStoredDesign(): DesignPreset {
  return normalizeDesignPreset(safeStorageGet(DESIGN_STORAGE_KEY))
}

function readStoredPalette(): PalettePreset {
  return normalizePalettePreset(safeStorageGet(PALETTE_STORAGE_KEY))
}

function readStoredPack(): string | undefined {
  const raw = safeStorageGet(PACK_STORAGE_KEY)
  if (raw && raw.trim() !== '') return raw.trim()
  const storedDesign = safeStorageGet(DESIGN_STORAGE_KEY)
  const storedPalette = safeStorageGet(PALETTE_STORAGE_KEY)
  if (!storedDesign && !storedPalette) return DEFAULT_PACK_PRESET
  return undefined
}

function readStoredDensity(): DensityPreset {
  const raw = safeStorageGet(DENSITY_STORAGE_KEY)
  if (raw === 'comfortable' || raw === 'compact') return raw
  return 'comfortable'
}

function readStoredFont(): FontPreset {
  return normalizeFontPreset(safeStorageGet(FONT_STORAGE_KEY))
}

function readStoredFontSize(): FontSizePreset {
  const raw = safeStorageGet(FONT_SIZE_STORAGE_KEY)
  if (raw != null && raw.trim() !== '') {
    return normalizeFontSize(raw)
  }
  if (readStoredDensity() === 'compact') return 14
  return DEFAULT_FONT_SIZE_PRESET
}

export function ThemeProvider({ children, ...props }: ThemeProviderProps) {
  const [design, setDesignState] = React.useState<DesignPreset>(readStoredDesign)
  const [palette, setPaletteState] = React.useState<PalettePreset>(readStoredPalette)
  const [pack, setPackState] = React.useState<string | undefined>(readStoredPack)
  const [density, setDensityState] = React.useState<DensityPreset>(readStoredDensity)
  const [font, setFontState] = React.useState<FontPreset>(readStoredFont)
  const [fontSize, setFontSizeState] = React.useState<FontSizePreset>(readStoredFontSize)

  const setDesign = React.useCallback((next: DesignPreset) => {
    const normalized = normalizeDesignPreset(next)
    withThemeTransition(() => {
      setDesignState(normalized)
      setPackState(undefined)
    })
    safeStorageSet(DESIGN_STORAGE_KEY, normalized)
    safeStorageSet(PACK_STORAGE_KEY, '')
  }, [])

  const setPalette = React.useCallback((next: PalettePreset) => {
    const normalized = normalizePalettePreset(next)
    withThemeTransition(() => setPaletteState(normalized))
    safeStorageSet(PALETTE_STORAGE_KEY, normalized)
  }, [])

  const setDensity = React.useCallback((next: DensityPreset) => {
    withThemeTransition(() => setDensityState(next))
    safeStorageSet(DENSITY_STORAGE_KEY, next)
  }, [])

  const setFont = React.useCallback((next: FontPreset) => {
    const normalized = normalizeFontPreset(next)
    withThemeTransition(() => setFontState(normalized))
    safeStorageSet(FONT_STORAGE_KEY, normalized)
  }, [])

  const setFontSize = React.useCallback((next: FontSizePreset) => {
    const safe = normalizeFontSize(next)
    setFontSizeState(safe)
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(safe))
  }, [])

  const applyAppearanceBundle = React.useCallback(
    (bundle: { design: DesignPreset; palette: PalettePreset; pack?: string }) => {
      const normalizedDesign = normalizeDesignPreset(bundle.design)
      const normalizedPalette = normalizePalettePreset(bundle.palette)
      const nextPack = bundle.pack ?? ''
      setDesignState(normalizedDesign)
      setPaletteState(normalizedPalette)
      setPackState(nextPack || undefined)
      safeStorageSet(DESIGN_STORAGE_KEY, normalizedDesign)
      safeStorageSet(PALETTE_STORAGE_KEY, normalizedPalette)
      safeStorageSet(PACK_STORAGE_KEY, nextPack)
    },
    [],
  )

  const resetAppearance = React.useCallback(() => {
    withThemeTransition(() => {
      setDesignState(DEFAULT_DESIGN_PRESET)
      setPaletteState(DEFAULT_PALETTE_PRESET)
      setPackState(DEFAULT_PACK_PRESET)
      setDensityState('comfortable')
      setFontState(DEFAULT_FONT_PRESET)
      setFontSizeState(DEFAULT_FONT_SIZE_PRESET)
    })
    safeStorageSet(DESIGN_STORAGE_KEY, DEFAULT_DESIGN_PRESET)
    safeStorageSet(PALETTE_STORAGE_KEY, DEFAULT_PALETTE_PRESET)
    safeStorageSet(PACK_STORAGE_KEY, DEFAULT_PACK_PRESET)
    safeStorageSet(DENSITY_STORAGE_KEY, 'comfortable')
    safeStorageSet(FONT_STORAGE_KEY, DEFAULT_FONT_PRESET)
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(DEFAULT_FONT_SIZE_PRESET))
  }, [])

  const value = React.useMemo(
    () => ({ design, palette, pack, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize, applyAppearanceBundle, resetAppearance }),
    [design, palette, pack, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize, applyAppearanceBundle, resetAppearance],
  )

  return (
    <NextThemesProvider {...props}>
      <DesignPreferencesContext.Provider value={value}>
        <ThemeTokens design={design} palette={palette} pack={pack} density={density} font={font} fontSize={fontSize} />
        {children}
      </DesignPreferencesContext.Provider>
    </NextThemesProvider>
  )
}

export function useDesignPreferences() {
  return React.useContext(DesignPreferencesContext)
}

function ThemeTokens({
  design,
  palette,
  pack,
  density,
  font,
  fontSize,
}: {
  design: DesignPreset
  palette: PalettePreset
  pack?: string
  density: DensityPreset
  font: FontPreset
  fontSize: FontSizePreset
}) {
  const { resolvedTheme } = useTheme()
  React.useLayoutEffect(() => {
    const root = document.documentElement
    root.classList.add('ui-theme')
    root.dataset.uiMode = resolvedTheme === 'dark' ? 'dark' : 'light'
    root.dataset.uiDesign = design
    root.dataset.uiMaterial = design === 'ios' ? 'liquid' : design === 'glass' ? 'glass' : 'solid'
    root.dataset.uiPalette = palette
    if (pack) {
      root.dataset.uiPack = pack
    } else {
      delete root.dataset.uiPack
    }
    root.dataset.uiFont = font
    root.dataset.uiFontSize = String(fontSize)
    root.style.setProperty('--ops-root-font-size', `${fontSize}px`)
    root.dataset.uiDensity = density
  }, [resolvedTheme, design, palette, pack, density, font, fontSize])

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
