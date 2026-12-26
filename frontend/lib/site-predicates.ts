import type { Channel, ChannelType, OwnedSite, SystemCapabilities } from "@/lib/api-types"

export type ManagedSiteKind = "main" | "owned"
export type ManagedSiteType = ChannelType | "mixed"

export interface ManagedSiteView {
  id: string
  name: string
  kind: ManagedSiteKind
  type: ManagedSiteType
  site?: OwnedSite
  channels: Channel[]
  healthSites: OwnedSite[]
}

export const DEDICATED_POOL_KINDS = new Set([
  "codex2api",
  "cpa",
  "claude_relay",
  "litellm",
  "gptload",
  "openai_pool",
])

export function isAccountPoolSite(site: OwnedSite): boolean {
  const role = String(site.site_role || "").toLowerCase()
  if (role === "pool") return true
  if (role === "site") return false
  const kind = String(site.site_kind || "").toLowerCase()
  if (DEDICATED_POOL_KINDS.has(kind)) return true
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("副站") || text.includes("主站") || text.includes("实例")) {
    return false
  }
  return (
    text.includes("号池") ||
    text.includes("pool") ||
    text.includes("codex2api") ||
    text.includes("codex2api-health") ||
    text.includes("cpa") ||
    text.includes("cli-proxy") ||
    text.includes("cliproxy") ||
    text.includes("claude-relay") ||
    text.includes("litellm") ||
    text.includes("gpt-load") ||
    text.includes("gptload") ||
    text.includes("chat2api") ||
    text.includes("voapi")
  )
}

export function accountPoolTypeLabel(site: OwnedSite): string {
  const kind = String(site.site_kind || "").toLowerCase()
  switch (kind) {
    case "sub2api":
      return "Sub2API"
    case "newapi":
      return "NewAPI"
    case "oneapi":
      return "One-API / Hub"
    case "veloera":
      return "Veloera"
    case "codex2api":
      return "Codex2API"
    case "cpa":
      return "CPA / CLIProxy"
    case "claude_relay":
      return "Claude-Relay"
    case "litellm":
      return "LiteLLM"
    case "gptload":
      return "GPT-Load"
    case "openai_pool":
      return "OpenAI 兼容池"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("codex2api") || text.includes("codex2api-health")) return "Codex2API"
  if (text.includes("cpa") || text.includes("cli-proxy") || text.includes("cliproxy")) return "CPA / CLIProxy"
  if (text.includes("veloera")) return "Veloera"
  if (text.includes("one-api") || text.includes("oneapi") || text.includes("one-hub")) return "One-API / Hub"
  if (text.includes("claude-relay")) return "Claude-Relay"
  if (text.includes("litellm")) return "LiteLLM"
  if (text.includes("gpt-load") || text.includes("gptload")) return "GPT-Load"
  if (text.includes("newapi")) return "NewAPI"
  if (text.includes("sub2api")) return "Sub2API"
  return "独立号池"
}

export function isPlatformSite(site: OwnedSite): boolean {
  if (isAccountPoolSite(site)) return false
  const role = String(site.site_role || "").toLowerCase()
  if (role === "site") return true
  const kind = String(site.site_kind || "").toLowerCase()
  if (["sub2api", "newapi", "oneapi", "veloera"].includes(kind)) return true
  const text = `${site.name} ${site.url}`.toLowerCase()
  return (
    text.includes("newapi") ||
    text.includes("sub2api") ||
    text.includes("oneapi") ||
    text.includes("veloera") ||
    text.includes("副站")
  )
}

export function isOwnedAccountPoolSite(site: OwnedSite): boolean {
  return site.enabled && isAccountPoolSite(site)
}

export function ownedPoolKindLabel(site: OwnedSite): string {
  const kind = String(site.site_kind || "").toLowerCase()
  if (kind === "cpa") return "CPA"
  if (kind === "codex2api") return "Codex2API"
  return kind ? kind.toUpperCase() : "自建号池"
}

export function isActiveNewAPI(site: OwnedSite): boolean {
  return (
    site.enabled &&
    isPlatformSite(site) &&
    ["newapi", "oneapi", "veloera"].includes(String(site.site_kind ?? "").toLowerCase())
  )
}

export function channelBelongsToSite(channel: Channel, site: OwnedSite): boolean {
  return channel.instance_id === `site:${site.id}`
}

export function inferSiteType(site: OwnedSite, channels: Channel[]): ManagedSiteView["type"] {
  const kind = String(site.site_kind || "").toLowerCase()
  if (kind === "newapi" || kind === "oneapi" || kind === "veloera") return "newapi"
  if (kind === "sub2api") return "sub2api"
  if (channels.length > 0) {
    const types = new Set(channels.map((channel) => channel.type))
    if (types.size === 1) return channels[0].type
    return "mixed"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("newapi")) return "newapi"
  if (text.includes("sub2")) return "sub2api"
  return "mixed"
}

export function buildManagedSites(sites: OwnedSite[], channels: Channel[]): ManagedSiteView[] {
  const platformSites = sites.filter(isPlatformSite)
  const healthSites = sites.filter((site) => !isPlatformSite(site))
  const ownedViews = platformSites.map((site) => {
    const matched = channels.filter((channel) => channelBelongsToSite(channel, site))
    return {
      id: `site:${site.id}`,
      name: site.name,
      kind: "owned" as const,
      type: inferSiteType(site, matched),
      site,
      channels: matched,
      healthSites: [site],
    }
  })

  return [
    {
      id: "main",
      name: "Sub2API 主站",
      kind: "main",
      type: "sub2api",
      channels: channels.filter((channel) => !channel.instance_id || channel.instance_id === "main"),
      healthSites,
    },
    ...ownedViews,
  ]
}

export function parseSelectedSiteID(selectedInstanceID: string | null | undefined): number | null {
  if (!selectedInstanceID || !selectedInstanceID.startsWith("site:")) return null
  const parsed = Number(selectedInstanceID.slice(5))
  return Number.isFinite(parsed) && parsed > 0 ? parsed : null
}

export function resolveActiveNewAPISite(
  isMainInstance: boolean,
  selectedInstanceID: string,
  sites: OwnedSite[] | null | undefined,
  capabilities: SystemCapabilities | null | undefined,
): OwnedSite | null {
  const active = (sites ?? []).filter(isActiveNewAPI)
  if (!isMainInstance) return active.find((site) => `site:${site.id}` === selectedInstanceID) ?? null
  if (!capabilities || capabilities.sub2api_configured || capabilities.sub2api_connected) return null
  return active.find((site) => site.id === capabilities.newapi_primary_site_id) ?? active[0] ?? null
}
