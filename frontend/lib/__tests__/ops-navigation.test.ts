import { describe, expect, it } from 'vitest'
import {
  workspaceNavigation,
  workspaceNavigationGroups,
  workspaceSection,
  workspaceTitle,
} from '@/lib/ops-navigation'

describe('ops-navigation', () => {
  it('exposes 4 clear workspace groups and 7 top-level navigation items', () => {
    expect(workspaceNavigationGroups.map((g) => g.label)).toEqual([
      '核心',
      '监控与调度',
      '渠道与倍率',
      '经营与财务',
    ])
    expect(workspaceNavigation.map((item) => item.path)).toEqual([
      '/',
      '/runtime',
      '/scheduler',
      '/security',
      '/rates',
      '/channels',
      '/analysis',
      '/ledger',
    ])
  })

  it('keeps backward compatibility for legacy routes', () => {
    expect(workspaceSection('/operations')).toBe('/rates')
    expect(workspaceSection('/operations', '?tab=channels')).toBe('/channels')
    expect(workspaceSection('/runtime', '?view=scheduler')).toBe('/scheduler')
    expect(workspaceSection('/runtime/alerts')).toBe('/runtime')
    expect(workspaceSection('/ledger/today')).toBe('/analysis')
    expect(workspaceSection('/analysis/channels')).toBe('/analysis')
    expect(workspaceSection('/pools')).toBe('/runtime')
    expect(workspaceSection('/status')).toBe('/runtime')
    expect(workspaceSection('/ledger/subscriptions')).toBe('/ledger')
    expect(workspaceSection('/ledger/recharges/events')).toBe('/ledger')
    expect(workspaceSection('/notifications')).toBe('/settings')
  })

  it('resolves descriptive Chinese titles for primary and auxiliary routes', () => {
    expect(workspaceTitle('/')).toBe('工作台')
    expect(workspaceNavigation.find((item) => item.path === '/')?.label).toBe('工作台')
    expect(workspaceTitle('/scheduler')).toBe('动态调度')
    expect(workspaceTitle('/security')).toBe('安全防护')
    expect(workspaceTitle('/runtime/alerts')).toBe('实时监控 · 异常与热态')
    expect(workspaceTitle('/status')).toBe('状态监控')
    expect(workspaceTitle('/pools')).toBe('号池管理')
    expect(workspaceTitle('/rates')).toBe('倍率守护')
    expect(workspaceTitle('/rates/pricing')).toBe('倍率守护 · 上游倍率核验')
    expect(workspaceTitle('/rates/auto-pricing')).toBe('倍率守护 · 自动调价保供')
    expect(workspaceTitle('/channels')).toBe('渠道管理')
    expect(workspaceTitle('/analysis')).toBe('经营分析')
    expect(workspaceTitle('/analysis/channels')).toBe('经营分析 · 渠道毛利排行')
    expect(workspaceTitle('/ledger')).toBe('财务核账')
    expect(workspaceTitle('/ledger/subscriptions')).toBe('财务核账 · 套餐账')
    expect(workspaceTitle('/ledger/recharges')).toBe('财务核账 · 充值汇总')
    expect(workspaceTitle('/ledger/recharges/events')).toBe('财务核账 · 充值明细')
  })

  it('exposes expandable children for runtime, rates, analysis, and ledger sections', () => {
    const runtime = workspaceNavigation.find((item) => item.path === '/runtime')
    const rates = workspaceNavigation.find((item) => item.path === '/rates')
    const analysis = workspaceNavigation.find((item) => item.path === '/analysis')
    const ledger = workspaceNavigation.find((item) => item.path === '/ledger')
    expect(runtime?.children?.map((c) => c.path)).toEqual(['/runtime', '/runtime/alerts', '/status', '/pools'])
    expect(rates?.children?.map((c) => c.path)).toEqual(['/rates', '/rates/pricing', '/rates/auto-pricing'])
    expect(analysis?.children?.map((c) => c.path)).toEqual(['/analysis', '/analysis/channels'])
    expect(ledger?.children?.map((c) => c.path)).toEqual([
      '/ledger',
      '/ledger/subscriptions',
      '/ledger/recharges',
      '/ledger/recharges/events',
    ])
  })
})
