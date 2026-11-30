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
      '总览',
      '监控与调度',
      '渠道与倍率',
      '经营与财务',
    ])
    expect(workspaceNavigation.map((item) => item.path)).toEqual([
      '/',
      '/runtime',
      '/scheduler',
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
    expect(workspaceSection('/ledger/today')).toBe('/analysis')
    expect(workspaceSection('/pools')).toBe('/runtime')
    expect(workspaceSection('/status')).toBe('/runtime')
    expect(workspaceSection('/ledger/subscriptions')).toBe('/ledger')
    expect(workspaceSection('/notifications')).toBe('/settings')
  })

  it('resolves descriptive Chinese titles for primary and auxiliary routes', () => {
    expect(workspaceTitle('/scheduler')).toBe('动态调度')
    expect(workspaceTitle('/status')).toBe('状态监控')
    expect(workspaceTitle('/pools')).toBe('号池管理')
    expect(workspaceTitle('/rates')).toBe('倍率守护')
    expect(workspaceTitle('/channels')).toBe('渠道管理')
    expect(workspaceTitle('/analysis')).toBe('经营分析')
    expect(workspaceTitle('/ledger')).toBe('财务核账')
    expect(workspaceTitle('/ledger/subscriptions')).toBe('财务核账 · 套餐账')
  })
})
