import { createContext } from "react"
import type { OwnedSite, SystemCapabilities } from "@/lib/api-types"
import { isPlatformSite } from "@/features/operations/shared"

export const RequestInstanceContext = createContext<string | null>(null)

export function isActiveNewAPI(site: OwnedSite) {
  return site.enabled && isPlatformSite(site) && ["newapi", "oneapi", "veloera"].includes(String(site.site_kind ?? "").toLowerCase())
}

export function workspaceInstances(sites: OwnedSite[], capabilities?: SystemCapabilities | null) {
  const sub2 = Boolean(capabilities?.sub2api_configured || capabilities?.sub2api_connected)
  const newapi = sites.filter(isActiveNewAPI)
  const primary = newapi.find(site => site.id === capabilities?.newapi_primary_site_id) ?? newapi[0]
  const dual = sub2 && newapi.length > 0
  return { sub2, newapi, primary, dual, showOverview: dual && capabilities?.show_instance_overview === true }
}

export function resolveWorkspaceID(requested: string, sites: OwnedSite[], capabilities?: SystemCapabilities | null) {
  const { sub2, newapi, primary } = workspaceInstances(sites, capabilities)
  if (newapi.some(site => requested === `site:${site.id}`)) return requested
  if (sub2) return "main"
  return primary ? `site:${primary.id}` : "unconfigured"
}
