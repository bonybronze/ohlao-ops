import * as React from 'react'
import {
  ThemeProvider as NextThemesProvider,
  useTheme,
  type ThemeProviderProps,
} from 'next-themes'
import { withThemeTransition } from '@/lib/theme-transition'
import { safeStorageGet, safeStorageSet } from '@/lib/utils'

export type DesignPreset = 'liquid-glass' | 'base' | 'geist' | 'astryx' | 'soft' | 'industrial'
export type PalettePreset = 'glacier' | 'black-gold' | 'neutral-black' | 'cobalt' | 'jade' | 'iris'
export type DensityPreset = 'comfortable' | 'compact'
export type FontPreset = 'geist' | 'system' | 'editorial' | 'mono'
export type FontSizePreset = number

export const MIN_FONT_SIZE = 13
export const MAX_FONT_SIZE = 19
export const DEFAULT_FONT_SIZE = 16

export const DEFAULT_DESIGN_PRESET: DesignPreset = 'liquid-glass'
export const DEFAULT_PALETTE_PRESET: PalettePreset = 'glacier'
export const DEFAULT_FONT_PRESET: FontPreset = 'geist'
export const DEFAULT_FONT_SIZE_PRESET: FontSizePreset = DEFAULT_FONT_SIZE

export interface ThemeBundle {
  id: string
  label: string
  badge: string
  description: string
  design: DesignPreset
  palette: PalettePreset
  mode: 'light' | 'dark'
  swatches: [string, string]
  preview: {
    bg: string
    surface: string
    accent: string
    text: string
    border: string
    glass: boolean
  }
}

export const THEME_BUNDLES: ThemeBundle[] = [
  {
    id: 'liquid-glacier',
    label: '冰川玻璃 · 液态玻璃',
    badge: '默认',
    description: '高透磨砂玻璃与冰川青蓝折射高光',
    design: 'liquid-glass',
    palette: 'glacier',
    mode: 'light',
    swatches: ['#EFF5FC', '#0E63E5'],
    preview: {
      bg: 'linear-gradient(135deg, #eef6ff 0%, #dcebff 100%)',
      surface: 'rgba(255, 255, 255, 0.86)',
      accent: '#0E63E5',
      text: '#1e293b',
      border: 'rgba(14, 99, 229, 0.22)',
      glass: true,
    },
  },
  {
    id: 'liquid-black-gold',
    label: '黑金流光 · 液态玻璃',
    badge: '黑金融合',
    description: '深邃曜石玻璃搭配 24K 香槟金棱线光泽',
    design: 'liquid-glass',
    palette: 'black-gold',
    mode: 'dark',
    swatches: ['#0B0A08', '#E2BE68'],
    preview: {
      bg: 'linear-gradient(135deg, #110f0b 0%, #241d11 100%)',
      surface: 'rgba(255, 240, 200, 0.09)',
      accent: '#E2BE68',
      text: '#f8f0dc',
      border: 'rgba(226, 190, 104, 0.32)',
      glass: true,
    },
  },
  {
    id: 'liquid-glacier-dark',
    label: '深海极光 · 液态玻璃',
    badge: '深邃护眼',
    description: '夜幕深海磨砂层与天青微光边缘',
    design: 'liquid-glass',
    palette: 'glacier',
    mode: 'dark',
    swatches: ['#091120', '#5CB2FF'],
    preview: {
      bg: 'linear-gradient(135deg, #071021 0%, #0f2442 100%)',
      surface: 'rgba(148, 203, 255, 0.11)',
      accent: '#5CB2FF',
      text: '#e6f3ff',
      border: 'rgba(92, 178, 255, 0.28)',
      glass: true,
    },
  },
]

export const DESIGN_PRESETS: Array<{ value: DesignPreset; label: string; description: string }> = [
  { value: 'liquid-glass', label: '液态玻璃', description: '多层通透磨砂 · 镜面折射棱线' },
  { value: 'base', label: '经典极简', description: '标准圆角 · 清爽均衡工作台' },
  { value: 'geist', label: '极简线框', description: '6px 利落控件 · 高反差网格边框' },
  { value: 'astryx', label: '轻盈层级', description: '柔和圆角 · 现代轻盈景深卡片' },
  { value: 'soft', label: '柔光纸感', description: '温润低对比表面 · 细腻边框层次' },
  { value: 'industrial', label: '硬朗仪表', description: '0px 锐角控制台 · 等宽精密读数' },
]

export const FONT_PRESETS: Array<{ value: FontPreset; label: string; sample: string; family: string }> = [
  {
    value: 'geist',
    label: '极简现代',
    sample: 'Aa',
    family: "'Geist Variable', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei UI', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', 'Segoe UI', sans-serif",
  },
  {
    value: 'system',
    label: '系统原生',
    sample: 'Aa',
    family: "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei UI', 'Microsoft YaHei', 'Noto Sans CJK SC', sans-serif",
  },
  {
    value: 'editorial',
    label: '雅致衬线',
    sample: '文',
    family: "'Georgia', 'Noto Serif SC', 'Source Han Serif SC', 'Songti SC', 'STZhongsong', 'FangSong', 'Microsoft YaHei UI', serif",
  },
  {
    value: 'mono',
    label: '极客等宽',
    sample: '01',
    family: "'Geist Mono Variable', 'JetBrains Mono', 'Cascadia Code', 'SF Mono', Consolas, 'PingFang SC', 'Microsoft YaHei UI', 'Noto Sans CJK SC', monospace",
  },
]

export const PALETTE_PRESETS: Array<{ value: PalettePreset; label: string; swatch: string }> = [
  { value: 'glacier', label: '冰川青蓝（默认）', swatch: '#0E63E5' },
  { value: 'black-gold', label: '黑金流光', swatch: '#D4AF37' },
  { value: 'neutral-black', label: '中性墨黑', swatch: '#282828' },
  { value: 'cobalt', label: '钴蓝', swatch: '#355ae8' },
  { value: 'jade', label: '翡翠绿', swatch: '#35765d' },
  { value: 'iris', label: '暮紫', swatch: '#675bb2' },
]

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
const DENSITY_STORAGE_KEY = 'ohlao_ops_ui_density_v1'
const FONT_STORAGE_KEY = 'ohlao_ops_ui_font_v1'
const FONT_SIZE_STORAGE_KEY = 'ohlao_ops_ui_font_size_v1'

interface DesignContextValue {
  design: DesignPreset
  palette: PalettePreset
  density: DensityPreset
  font: FontPreset
  fontSize: FontSizePreset
  setDesign: (next: DesignPreset) => void
  setPalette: (next: PalettePreset) => void
  setDensity: (next: DensityPreset) => void
  setFont: (next: FontPreset) => void
  setFontSize: (next: FontSizePreset) => void
  applyAppearanceBundle: (bundle: { design: DesignPreset; palette: PalettePreset }) => void
  resetAppearance: () => void
}

const DesignPreferencesContext = React.createContext<DesignContextValue>({
  design: DEFAULT_DESIGN_PRESET,
  palette: DEFAULT_PALETTE_PRESET,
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
  const raw = safeStorageGet(DESIGN_STORAGE_KEY)
  if (
    raw === 'liquid-glass' ||
    raw === 'base' ||
    raw === 'geist' ||
    raw === 'astryx' ||
    raw === 'soft' ||
    raw === 'industrial'
  ) {
    return raw
  }
  return DEFAULT_DESIGN_PRESET
}

function readStoredPalette(): PalettePreset {
  const raw = safeStorageGet(PALETTE_STORAGE_KEY)
  if (
    raw === 'glacier' ||
    raw === 'black-gold' ||
    raw === 'neutral-black' ||
    raw === 'cobalt' ||
    raw === 'jade' ||
    raw === 'iris'
  ) {
    return raw
  }
  return DEFAULT_PALETTE_PRESET
}

function readStoredDensity(): DensityPreset {
  const raw = safeStorageGet(DENSITY_STORAGE_KEY)
  if (raw === 'comfortable' || raw === 'compact') return raw
  return 'comfortable'
}

function readStoredFont(): FontPreset {
  const raw = safeStorageGet(FONT_STORAGE_KEY)
  if (raw === 'geist' || raw === 'system' || raw === 'editorial' || raw === 'mono') return raw
  return DEFAULT_FONT_PRESET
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
  const [density, setDensityState] = React.useState<DensityPreset>(readStoredDensity)
  const [font, setFontState] = React.useState<FontPreset>(readStoredFont)
  const [fontSize, setFontSizeState] = React.useState<FontSizePreset>(readStoredFontSize)

  const setDesign = React.useCallback((next: DesignPreset) => {
    withThemeTransition(() => setDesignState(next))
    safeStorageSet(DESIGN_STORAGE_KEY, next)
  }, [])

  const setPalette = React.useCallback((next: PalettePreset) => {
    withThemeTransition(() => setPaletteState(next))
    safeStorageSet(PALETTE_STORAGE_KEY, next)
  }, [])

  const setDensity = React.useCallback((next: DensityPreset) => {
    withThemeTransition(() => setDensityState(next))
    safeStorageSet(DENSITY_STORAGE_KEY, next)
  }, [])

  const setFont = React.useCallback((next: FontPreset) => {
    withThemeTransition(() => setFontState(next))
    safeStorageSet(FONT_STORAGE_KEY, next)
  }, [])

  const setFontSize = React.useCallback((next: FontSizePreset) => {
    const safe = normalizeFontSize(next)
    setFontSizeState(safe)
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(safe))
  }, [])

  const applyAppearanceBundle = React.useCallback(
    (bundle: { design: DesignPreset; palette: PalettePreset }) => {
      setDesignState(bundle.design)
      setPaletteState(bundle.palette)
      safeStorageSet(DESIGN_STORAGE_KEY, bundle.design)
      safeStorageSet(PALETTE_STORAGE_KEY, bundle.palette)
    },
    [],
  )

  const resetAppearance = React.useCallback(() => {
    withThemeTransition(() => {
      setDesignState(DEFAULT_DESIGN_PRESET)
      setPaletteState(DEFAULT_PALETTE_PRESET)
      setDensityState('comfortable')
      setFontState(DEFAULT_FONT_PRESET)
      setFontSizeState(DEFAULT_FONT_SIZE_PRESET)
    })
    safeStorageSet(DESIGN_STORAGE_KEY, DEFAULT_DESIGN_PRESET)
    safeStorageSet(PALETTE_STORAGE_KEY, DEFAULT_PALETTE_PRESET)
    safeStorageSet(DENSITY_STORAGE_KEY, 'comfortable')
    safeStorageSet(FONT_STORAGE_KEY, DEFAULT_FONT_PRESET)
    safeStorageSet(FONT_SIZE_STORAGE_KEY, String(DEFAULT_FONT_SIZE_PRESET))
  }, [])

  const value = React.useMemo(
    () => ({ design, palette, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize, applyAppearanceBundle, resetAppearance }),
    [design, palette, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize, applyAppearanceBundle, resetAppearance],
  )

  return (
    <NextThemesProvider {...props}>
      <DesignPreferencesContext.Provider value={value}>
        <ThemeTokens design={design} palette={palette} density={density} font={font} fontSize={fontSize} />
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
  density,
  font,
  fontSize,
}: {
  design: DesignPreset
  palette: PalettePreset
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
    root.dataset.uiPalette = palette
    root.dataset.uiFont = font
    root.dataset.uiFontSize = String(fontSize)
    root.style.setProperty('--ops-root-font-size', `${fontSize}px`)
    root.dataset.uiDensity = density
  }, [resolvedTheme, design, palette, density, font, fontSize])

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
