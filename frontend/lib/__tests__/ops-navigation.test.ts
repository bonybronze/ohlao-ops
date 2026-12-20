import { describe, expect, it } from 'vitest'
import {
  workspaceNavigation,
  workspaceNavigationGroups,
  workspaceRouteCommands,
  workspaceSection,
  workspaceTitle,
} from '@/lib/ops-navigation'

describe('ops-navigation', () => {
  it('exposes 4 clear workspace groups and 9 top-level navigation items including optional overview', () => {
    expect(workspaceNavigationGroups.map((g) => g.label)).toEqual([
      '核心',
      '监控与调度',
      '渠道与倍率',
      '经营与财务',
    ])
    expect(workspaceRouteCommands.some(route => route.path === '/overview')).toBe(true)
    expect(workspaceNavigation.map((item) => item.path)).toEqual([
      '/',
      '/overview',
      '/autopilot',
      '/runtime',
      '/scheduler',
      '/security',
      '/channels',
      '/analysis',
      '/ledger',
    ])
  })

  it('keeps backward compatibility for legacy routes', () => {
    expect(workspaceSection('/autopilot')).toBe('/autopilot')
    expect(workspaceSection('/channels/keys', '?view=inbox&group_id=12')).toBe('/autopilot')
    expect(workspaceSection('/channels/key-hub')).toBe('/channels')
    expect(workspaceSection('/operations')).toBe('/channels')
    expect(workspaceSection('/operations', '?tab=channels')).toBe('/channels')
    expect(workspaceSection('/rates')).toBe('/scheduler')
    expect(workspaceSection('/rates/pricing')).toBe('/channels')
    expect(workspaceSection('/rates/auto-pricing')).toBe('/autopilot')
    expect(workspaceSection('/channels/keys')).toBe('/channels')
    expect(workspaceSection('/channels/pricing')).toBe('/channels')
    expect(workspaceSection('/runtime', '?view=scheduler')).toBe('/scheduler')
    expect(workspaceSection('/runtime/alerts')).toBe('/runtime')
    expect(workspaceSection('/ledger/today')).toBe('/analysis')
    expect(workspaceSection('/analysis/channels')).toBe('/analysis')
    expect(workspaceSection('/pools')).toBe('/channels')
    expect(workspaceSection('/status')).toBe('/runtime')
    expect(workspaceSection('/ledger/subscriptions')).toBe('/ledger')
    expect(workspaceSection('/ledger/recharges/events')).toBe('/ledger')
    expect(workspaceSection('/proxy-pools')).toBe('/settings')
    expect(workspaceSection('/notifications')).toBe('/settings')
  })

  it('resolves descriptive Chinese titles for primary and auxiliary routes', () => {
    expect(workspaceTitle('/')).toBe('工作台')
    expect(workspaceNavigation.find((item) => item.path === '/')?.label).toBe('工作台')
    expect(workspaceTitle('/autopilot')).toBe('智能调控')
    expect(workspaceTitle('/scheduler')).toBe('分组运营')
    expect(workspaceTitle('/scheduler', '?tab=rates')).toBe('分组运营 · 倍率守卫')
    expect(workspaceTitle('/security')).toBe('安全防护')
    expect(workspaceTitle('/runtime/alerts')).toBe('实时监控 · 异常与热态')
    expect(workspaceTitle('/status')).toBe('状态监控')
    expect(workspaceTitle('/pools')).toBe('渠道管理 · 自有号池')
    expect(workspaceTitle('/rates')).toBe('分组运营 · 倍率守卫')
    expect(workspaceTitle('/channels/key-hub')).toBe('渠道管理 · 全网密钥池')
    expect(workspaceTitle('/channels/keys')).toBe('渠道管理 · 单渠道密钥')
    expect(workspaceTitle('/channels/models')).toBe('渠道管理 · 上游模型广场')
    expect(workspaceTitle('/channels/pricing')).toBe('渠道管理 · 实扣成本核验')
    expect(workspaceTitle('/rates/pricing')).toBe('渠道管理 · 实扣成本核验')
    expect(workspaceTitle('/rates/auto-pricing')).toBe('智能调控 · 自动调价')
    expect(workspaceTitle('/channels')).toBe('渠道管理')
    expect(workspaceTitle('/analysis')).toBe('经营分析')
    expect(workspaceTitle('/analysis/channels')).toBe('经营分析 · 渠道毛利排行')
    expect(workspaceTitle('/ledger')).toBe('财务核账')
    expect(workspaceTitle('/ledger/subscriptions')).toBe('财务核账 · 套餐账')
    expect(workspaceTitle('/ledger/recharges')).toBe('财务核账 · 充值台账')
    expect(workspaceTitle('/ledger/recharges/events')).toBe('财务核账 · 充值明细')
  })

  it('exposes expandable children for runtime, channels, analysis, and ledger sections', () => {
    const runtime = workspaceNavigation.find((item) => item.path === '/runtime')
    const channels = workspaceNavigation.find((item) => item.path === '/channels')
    const analysis = workspaceNavigation.find((item) => item.path === '/analysis')
    const ledger = workspaceNavigation.find((item) => item.path === '/ledger')
    expect(runtime?.children?.map((c) => c.path)).toEqual(['/runtime', '/status'])
    expect(channels?.children?.map((c) => c.path)).toEqual([
      '/channels',
      '/channels/key-hub',
      '/channels/models',
      '/channels/pricing',
      '/pools',
    ])
    expect(analysis?.children?.map((c) => c.path)).toEqual(['/analysis', '/analysis/channels'])
    expect(ledger?.children?.map((c) => c.path)).toEqual([
      '/ledger',
      '/ledger/subscriptions',
      '/ledger/recharges',
    ])
  })

  it('derives command palette route catalog directly from navigation groups and auxiliary settings routes', () => {
    const commandPaths = workspaceRouteCommands.map((item) => item.path)
    expect(commandPaths).toContain('/autopilot')
    expect(commandPaths).toContain('/scheduler?tab=rates')
    expect(commandPaths).toContain('/runtime/alerts')
    expect(commandPaths).toContain('/channels/key-hub')
    expect(commandPaths).toContain('/channels/keys')
    expect(commandPaths).toContain('/channels/models')
    expect(commandPaths).toContain('/channels/pricing')
    expect(commandPaths).toContain('/pools')
    expect(commandPaths).toContain('/ledger/recharges/events')
    expect(commandPaths).toContain('/proxy-pools')
    expect(commandPaths).toContain('/captcha')
    expect(commandPaths).toContain('/notifications')
    expect(commandPaths).toContain('/settings')
    const runtimeRoot = workspaceRouteCommands.find((item) => item.path === '/runtime')
    const ledgerRoot = workspaceRouteCommands.find((item) => item.path === '/ledger')
    expect(runtimeRoot?.title).toBe('运行与异常')
    expect(ledgerRoot?.title).toBe('历史日结')
  })
})
