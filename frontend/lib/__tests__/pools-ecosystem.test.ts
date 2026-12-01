import { describe, expect, it } from 'vitest'
import { accountPoolTypeLabel, isAccountPoolSite } from '@/features/pools/shared'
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
      [{ site_kind: 'sub2api' }, 'Sub2API'],
      [{ site_kind: 'newapi' }, 'NewAPI'],
      [{ site_kind: 'oneapi' }, 'One-API / Hub'],
      [{ site_kind: 'veloera' }, 'Veloera'],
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
      expect(accountPoolTypeLabel(site)).toBe(wantLabel)
    }
  })
})
