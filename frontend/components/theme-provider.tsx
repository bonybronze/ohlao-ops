import * as React from 'react'
import {
  ThemeProvider as NextThemesProvider,
  useTheme,
  type ThemeProviderProps,
} from 'next-themes'

export type DesignPreset = 'liquid-glass' | 'base' | 'geist' | 'astryx' | 'soft' | 'industrial'
export type PalettePreset = 'glacier' | 'black-gold' | 'neutral-black' | 'cobalt' | 'jade' | 'iris'
export type DensityPreset = 'comfortable' | 'compact'

export const DEFAULT_DESIGN_PRESET: DesignPreset = 'liquid-glass'
export const DEFAULT_PALETTE_PRESET: PalettePreset = 'glacier'

export interface ThemeBundle {
  id: string
  label: string
  badge: string
  description: string
  design: DesignPreset
  palette: PalettePreset
  mode: 'light' | 'dark'
  swatches: [string, string]
}

export const THEME_BUNDLES: ThemeBundle[] = [
  {
    id: 'liquid-glacier',
    label: '液态玻璃 · 冰川',
    badge: '默认',
    description: '高透磨砂玻璃与冰川青蓝折射高光',
    design: 'liquid-glass',
    palette: 'glacier',
    mode: 'light',
    swatches: ['#EFF5FC', '#0E63E5'],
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
  },
]

export const DESIGN_PRESETS: Array<{ value: DesignPreset; label: string; description: string }> = [
  { value: 'liquid-glass', label: '液态玻璃 Liquid Glass（默认）', description: '多层通透磨砂 · 镜面折射棱线' },
  { value: 'base', label: '精简工作台', description: '平衡圆角 · 推荐日常高频运营' },
  { value: 'geist', label: '墨界 Geist', description: '6px 控件 / 高反差极简网格面板' },
  { value: 'astryx', label: '素构 Astryx', description: '柔和圆角 · 现代轻盈层级' },
  { value: 'soft', label: '柔光 Soft', description: '温和表面与细腻边框层次' },
  { value: 'industrial', label: '工业仪器', description: '0px 硬朗仪表与等宽读数' },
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

const DESIGN_STORAGE_KEY = 'ohlao_ops_ui_design_v1'
const PALETTE_STORAGE_KEY = 'ohlao_ops_ui_palette_v1'
const DENSITY_STORAGE_KEY = 'ohlao_ops_ui_density_v1'

interface DesignContextValue {
  design: DesignPreset
  palette: PalettePreset
  density: DensityPreset
  setDesign: (next: DesignPreset) => void
  setPalette: (next: PalettePreset) => void
  setDensity: (next: DensityPreset) => void
}

const DesignPreferencesContext = React.createContext<DesignContextValue>({
  design: DEFAULT_DESIGN_PRESET,
  palette: DEFAULT_PALETTE_PRESET,
  density: 'comfortable',
  setDesign: () => {},
  setPalette: () => {},
  setDensity: () => {},
})

function readStoredDesign(): DesignPreset {
  if (typeof window === 'undefined') return DEFAULT_DESIGN_PRESET
  const raw = window.localStorage.getItem(DESIGN_STORAGE_KEY)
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
  if (typeof window === 'undefined') return DEFAULT_PALETTE_PRESET
  const raw = window.localStorage.getItem(PALETTE_STORAGE_KEY)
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
  if (typeof window === 'undefined') return 'comfortable'
  const raw = window.localStorage.getItem(DENSITY_STORAGE_KEY)
  if (raw === 'comfortable' || raw === 'compact') return raw
  return 'comfortable'
}

export function ThemeProvider({ children, ...props }: ThemeProviderProps) {
  const [design, setDesignState] = React.useState<DesignPreset>(readStoredDesign)
  const [palette, setPaletteState] = React.useState<PalettePreset>(readStoredPalette)
  const [density, setDensityState] = React.useState<DensityPreset>(readStoredDensity)

  const setDesign = React.useCallback((next: DesignPreset) => {
    setDesignState(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(DESIGN_STORAGE_KEY, next)
    }
  }, [])

  const setPalette = React.useCallback((next: PalettePreset) => {
    setPaletteState(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(PALETTE_STORAGE_KEY, next)
    }
  }, [])

  const setDensity = React.useCallback((next: DensityPreset) => {
    setDensityState(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(DENSITY_STORAGE_KEY, next)
    }
  }, [])

  const value = React.useMemo(
    () => ({ design, palette, density, setDesign, setPalette, setDensity }),
    [design, palette, density, setDesign, setPalette, setDensity],
  )

  return (
    <NextThemesProvider {...props}>
      <DesignPreferencesContext.Provider value={value}>
        <ThemeTokens design={design} palette={palette} density={density} />
        {children}
      </DesignPreferencesContext.Provider>
    </NextThemesProvider>
  )
}

export function useDesignPreferences() {
  return React.useContext(DesignPreferencesContext)
}

function ThemeTokens({ design, palette, density }: { design: DesignPreset; palette: PalettePreset; density: DensityPreset }) {
  const { resolvedTheme } = useTheme()
  React.useLayoutEffect(() => {
    const root = document.documentElement
    root.classList.add('ui-theme')
    root.dataset.uiMode = resolvedTheme === 'dark' ? 'dark' : 'light'
    root.dataset.uiDesign = design
    root.dataset.uiPalette = palette
    root.dataset.uiFont = 'geist'
    root.dataset.uiDensity = density
  }, [resolvedTheme, design, palette, density])
  return null
}
