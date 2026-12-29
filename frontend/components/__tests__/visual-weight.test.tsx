import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { readResolvedCss } from '@/lib/test-css-loader'

const globalsEntryPath = path.resolve(__dirname, '../../app/globals.css')
const globalsCss = readResolvedCss(globalsEntryPath)
const kpiRow = fs.readFileSync(path.resolve(__dirname, '../../features/dashboard/kpi-row.tsx'), 'utf8')
const securityHero = fs.readFileSync(path.resolve(__dirname, '../../features/security/defense-cards.tsx'), 'utf8')

describe('visual weight token ladder', () => {
  it('defines surface/emphasis/number/status tokens derived from theme --ui-*', () => {
    for (const token of [
      '--ops-surface-canvas:',
      '--ops-surface-canvas-deep:',
      '--ops-surface-panel:',
      '--ops-surface-raised:',
      '--ops-surface-inverse:',
      '--ops-surface-inverse-raised:',
      '--ops-on-inverse:',
      '--ops-on-inverse-muted:',
      '--ops-text-strong:',
      '--ops-text-default:',
      '--ops-text-muted:',
      '--ops-num-weight-hero:',
      '--ops-num-weight-primary:',
      '--ops-num-weight-secondary:',
      '--ops-status-success-fg:',
      '--ops-status-warning-bg:',
      '--ops-status-danger-solid:',
      '--ops-status-info-on-inverse:',
    ]) {
      expect(globalsCss).toContain(token)
    }
    // 派生自主题 token（oklch 丝绸霜白阶梯，拒绝水泥灰），12 套主题包自动跟随
    expect(globalsCss).toContain('--ops-surface-canvas: color-mix(in oklch, var(--ui-canvas) 97%')
    expect(globalsCss).toContain('--ops-surface-canvas-deep: color-mix(in oklch, var(--ui-surface) 92%')
    expect(globalsCss).toContain('--muted: color-mix(in oklch, var(--ui-soft) 96%')
    expect(globalsCss).not.toContain('var(--ui-soft) 82%, var(--ui-text) 18%')
    expect(globalsCss).toContain('--ops-surface-inverse: color-mix(in oklch, var(--ui-text) 86%, var(--ui-accent) 14%)')
  })

  it('anchors sidebar/topbar/hero on the ladder without muddy noise or patch layer', () => {
    expect(globalsCss).toContain('--ops-panel-side:var(--ops-surface-canvas-deep)')
    expect(globalsCss).toContain('--ops-base:var(--ops-surface-canvas)')
    expect(globalsCss).toContain(":is([data-slot='card'],.ops-surface,.ops-panel,.ui-craft-card-inner):not(.ops-kpi-hero)")
    expect(globalsCss).toMatch(/\.ops-kpi-hero\{[^}]*--ops-surface-inverse/s)
    expect(globalsCss).toContain('color-mix(in oklch,var(--ops-surface-panel) 95%,transparent)')
    expect(globalsCss).not.toContain('rgba(255,205,170')
  })

  it('inherits dark-mode anti-plastic borders & shadows directly from upstream @ai-design-system/tokens without local design overrides', () => {
    expect(globalsCss).toContain("@import '@ai-design-system/styles/tailwind-bridge.css' layer(app);")
    expect(globalsCss).toContain('--ops-style-border:var(--ui-frame,var(--ops-base-border))')
    expect(globalsCss).toContain('--ops-style-card-shadow:var(--ui-shadow,none)')
    const localDesignOverridePattern = new RegExp(`data-ui-design=['"][^'"]+['"]\\{` + `--ui-radius:`)
    expect(globalsCss).not.toMatch(localDesignOverridePattern)
    expect(globalsCss).toContain('@keyframes ops-aurora-breathe')
    expect(globalsCss).toContain('html[data-ops-scrolling="true"] .ops-shell::before{animation-play-state:paused}')
    expect(globalsCss).not.toContain('backdrop-filter: blur(var(--ui-blur-lg)) saturate(1.45);')
    expect(globalsCss).toContain('--ops-surface-panel: color-mix(in oklch, color-mix(in oklch, var(--ui-canvas) 90.5%, #ffffff 9.5%) 94.5%, var(--ui-accent) 5.5%)')
    expect(globalsCss).toContain('--ops-glass-glow-color:')
    expect(globalsCss).not.toContain('--ops-glass-hover-highlight:radial-gradient')
    expect(globalsCss).not.toContain('--ops-glass-hover-lift:-1.5px')
    expect(globalsCss).not.toContain('rgba(214,140,84')
    expect(globalsCss).not.toContain('90%,#fff3df')
  })

  it('prevents subpixel blur on primary button hover, ghost pill shadows, and delegates optical spotlight upstream', () => {
    expect(globalsCss).not.toContain('translateY(-.5px)')
    expect(globalsCss).not.toContain('translateY(0.5px)')
    expect(globalsCss).not.toContain('filter:brightness(1.06)')
    expect(globalsCss).not.toContain('inset 0 1px 0 rgba(255, 255, 255, 0.72)')
    expect(globalsCss).toContain("[data-slot='button']:not([data-variant='ghost']):not([data-variant='link']):not([data-variant='default']):not([data-variant='destructive'])")
    expect(globalsCss).not.toContain('.ops-shell main .space-y-3>*+*{margin-top:1rem}')
    expect(globalsCss).toContain('header.ops-workspace-header :is([data-slot="button"], .ops-btn)')
    expect(globalsCss).toContain('--text-xs: 0.8125rem;')
    expect(globalsCss).toContain('--text-sm: 0.9375rem;')
    expect(globalsCss).toContain('--ops-radius-inner:max(0px,calc(var(--ops-radius-panel) - 6px))')
    expect(globalsCss).toContain('--ops-style-control-radius:var(--ui-radius-control-capped,var(--ui-radius,6px))')
    expect(globalsCss).not.toContain('--ops-style-control-radius:999px')
    expect(globalsCss).not.toContain('min(var(--ops-radius-control),8px)')
    // 防止全局未限定 [data-state='checked'] 污染 Checkbox / Switch 顶缘白边，且禁止主按钮多层渐变+黑框叠影
    expect(globalsCss).not.toContain(":is([aria-selected='true'],[data-state='checked']")
    expect(globalsCss).not.toContain("background-image: linear-gradient(180deg, rgba(255, 255, 255, 0.11)")
    expect(globalsCss).toContain("[data-slot='dialog-content']")
    // 指针聚光统一委托上游 .ui-optical-surface / .ui-optical-nav + --ui-spot-x/--ui-spot-y（禁止本地重复 radial-gradient）
    expect(globalsCss).not.toContain('radial-gradient(20rem 11rem')
    expect(globalsCss).not.toContain('radial-gradient(9rem 5rem')
    expect(globalsCss).not.toContain('--ops-mx')
    expect(globalsCss).toContain('--ops-nav-glow-color:')
    expect(globalsCss).toContain('--ui-spot-nav:var(--ops-nav-glow-color)')
    expect(globalsCss).toContain('@keyframes ops-submenu-in')
    expect(globalsCss).toContain('--ops-card-glow-core:')
    expect(globalsCss).toContain('--ops-card-glow-color:')
    expect(globalsCss).toContain('--ops-card-rim-color:')
    expect(globalsCss).toContain('--ui-spot-glow-core:var(--ops-card-glow-core)')
    expect(globalsCss).toContain('--ui-spot-rim:var(--ops-card-rim-color)')
    expect(globalsCss).toContain('.ops-kpi-cue')
    expect(globalsCss).toContain("button:not([data-slot='switch']):not([data-slot='checkbox']):not([data-slot='card']):not(.ops-back-to-top)")
    expect(globalsCss).toContain(':not(.ops-kpi-hero):not(.ops-back-to-top)')
    expect(globalsCss).toContain('@keyframes ops-btt-halo')
    expect(globalsCss).toContain('.ops-btt-progress')
    expect(globalsCss).toContain("background:var(--ui-btn-bg,var(--ops-surface-panel))")
    expect(globalsCss).not.toContain('color-mix(in srgb, var(--ops-text-default) 22%, transparent)')
    expect(globalsCss).not.toContain('--ops-base-border:var(--ops-surface-border)')
    expect(globalsCss).not.toContain(':is([data-slot="card"].ops-surface.ops-card-motion):not(.border-0)')
  })

  it('keeps solid status pills on solid tokens (white text contrast)', () => {
    expect(globalsCss).toContain('.ops-status-solid-danger { background: var(--ops-status-danger-solid); color: #ffffff; }')
    expect(globalsCss).not.toContain('--danger:#d92d20')
  })

  it('workbench hero and security hero both use inverse text tokens on dark anchor cards', () => {
    expect(kpiRow).toContain('ops-num-hero')
    expect(kpiRow).toContain('text-[var(--ops-on-inverse)]')
    expect(kpiRow).toContain('text-[var(--ops-status-success-on-inverse)]')
    expect(kpiRow).toContain('ops-num-primary')
    expect(securityHero).toContain('text-[var(--ops-on-inverse)]')
    expect(securityHero).toContain('text-[var(--ops-on-inverse-muted)]')
    expect(securityHero).toContain('text-[var(--ops-status-success-on-inverse)]')
  })

  it('keeps globals.css as a thin layer manifest and separates the 5 layered style modules', () => {
    const rawManifest = fs.readFileSync(globalsEntryPath, 'utf8')
    const manifestLines = rawManifest.replace(/\r?\n$/, '').split(/\r?\n/)
    expect(manifestLines.length).toBeLessThanOrEqual(45)
    expect(rawManifest).toContain('@layer reset, theme, base, components, languages, effects, tokens, utilities, app;')
    expect(rawManifest).not.toContain('@layer tokens {')
    expect(rawManifest).not.toContain('@layer base {')
    expect(rawManifest).not.toContain('@layer components {')
    expect(rawManifest).not.toContain('@layer app {')

    const stylesDir = path.resolve(__dirname, '../../styles')
    const expectedModules: Array<[string, string]> = [
      ['tokens.css', '@layer tokens {'],
      ['base.css', '@layer base {'],
      ['components.css', '@layer components {'],
      ['app-surfaces.css', '@layer app {'],
      ['app-themes.css', '@layer app {'],
    ]
    for (const [filename, expectedDirective] of expectedModules) {
      const fullPath = path.join(stylesDir, filename)
      expect(fs.existsSync(fullPath), `${filename} must exist under frontend/styles/`).toBe(true)
      const content = fs.readFileSync(fullPath, 'utf8')
      expect(content.trim().length).toBeGreaterThan(0)
      expect(content).toContain(expectedDirective)
      expect(rawManifest).toContain(`@import '../styles/${filename}';`)
    }
  })

  it('forbids legacy @/components/ui/badge imports and <Badge> usage across frontend source', () => {
    const frontendRoot = path.resolve(__dirname, '../..')
    expect(fs.existsSync(path.join(frontendRoot, 'components/ui/badge.tsx'))).toBe(false)
    const violations: string[] = []
    const walk = (dir: string) => {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name)
        if (entry.isDirectory()) {
          if (entry.name === '__tests__' || entry.name === 'node_modules') continue
          walk(full)
        } else if (/\.(tsx|ts)$/.test(entry.name)) {
          const text = fs.readFileSync(full, 'utf8')
          if (text.includes('@/components/ui/badge') || /<Badge\b/.test(text)) {
            violations.push(path.relative(frontendRoot, full))
          }
        }
      }
    }
    for (const sub of ['app', 'components', 'features']) {
      walk(path.join(frontendRoot, sub))
    }
    expect(violations).toEqual([])
  })
})
