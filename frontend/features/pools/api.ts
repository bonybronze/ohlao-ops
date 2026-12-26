import { apiFetch } from "@/lib/api"

export function checkOwnedSiteById(siteID: number): Promise<unknown> {
  return apiFetch(`/owned-sites/${siteID}/check`, { method: "POST" })
}

export function deleteOwnedSiteById(siteID: number): Promise<unknown> {
  return apiFetch(`/owned-sites/${siteID}`, { method: "DELETE" })
}
