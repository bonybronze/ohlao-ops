import { describe, expect, it } from 'vitest'
import { accountPoolTypeLabel, isAccountPoolSite } from '@/features/pools/shared'
import { isPlatformSite } from '@/features/operations/shared'
import type { OwnedSite } from '@/lib/api-types'

function mockSite(overrides: Partial<OwnedSite>): OwnedSite {
  return {
    id: 1,
    name: 'Pool',
    url: 'https://demo.example.com',
    site_kind: 'custom',
    expected_status: 200,
    enabled: true,
    sort_order: 1,
    collector_enabled: true,
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
    ...overrides,
  } as OwnedSite
}

describe('open-source pool ecosystem recognition', () => {
  it('recognizes Sub2API, NewAPI and major GitHub open-source pools in overall view', () => {
    const cases: Array<[Partial<OwnedSite>, string]> = [
      [{ site_kind: 'sub2api', site_role: 'pool' }, 'Sub2API'],
      [{ site_kind: 'newapi', site_role: 'pool' }, 'NewAPI'],
      [{ site_kind: 'oneapi', site_role: 'pool' }, 'One-API / Hub'],
      [{ site_kind: 'veloera', site_role: 'pool' }, 'Veloera'],
      [{ site_kind: 'codex2api' }, 'Codex2API'],
      [{ site_kind: 'cpa' }, 'CPA / CLIProxy'],
      [{ site_kind: 'claude_relay' }, 'Claude-Relay'],
      [{ site_kind: 'litellm' }, 'LiteLLM'],
      [{ site_kind: 'gptload' }, 'GPT-Load'],
      [{ site_kind: 'openai_pool' }, 'OpenAI 兼容池'],
    ]

    for (const [override, wantLabel] of cases) {
      const site = mockSite(override)
      expect(isAccountPoolSite(site)).toBe(true)
      expect(isPlatformSite(site)).toBe(false)
      expect(accountPoolTypeLabel(site)).toBe(wantLabel)
    }
  })

  it('keeps NewAPI / Sub2API secondary sites out of pools unless explicitly marked as pool', () => {
    const newapiSite = mockSite({ name: 'NewAPI 副站', url: 'https://new.example.com', site_kind: 'newapi', site_role: '' })
    const sub2Site = mockSite({ name: 'Sub2API 备用站', url: 'https://sub2.example.com', site_kind: 'sub2api', site_role: '' })
    const namedPool = mockSite({ name: 'NewAPI 自建号池', url: 'https://pool.example.com', site_kind: 'newapi', site_role: '' })

    expect(isAccountPoolSite(newapiSite)).toBe(false)
    expect(isPlatformSite(newapiSite)).toBe(true)
    expect(isAccountPoolSite(sub2Site)).toBe(false)
    expect(isPlatformSite(sub2Site)).toBe(true)
    expect(isAccountPoolSite(namedPool)).toBe(true)
    expect(isPlatformSite(namedPool)).toBe(false)
  })

  it('does not treat custom probes named 主站 as duplicate platform instances', () => {
    const customMainProbe = mockSite({
      name: 'OHLao 主站',
      url: 'https://ohlaoo.com/',
      site_kind: 'custom',
      site_role: '',
    })

    expect(isAccountPoolSite(customMainProbe)).toBe(false)
    expect(isPlatformSite(customMainProbe)).toBe(false)
  })
})
