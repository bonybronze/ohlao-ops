import { describe, expect, it } from "vitest"
import { resolveWorkspaceID, workspaceInstances } from "@/lib/instance-scope"
import { workspaceRouteAvailable } from "@/lib/ops-navigation"
import type { OwnedSite, SystemCapabilities } from "@/lib/api-types"

const primary = { id: 2, site_role: "site", name: "NewAPI", url: "https://same.example", enabled: true, site_kind: "newapi" } as OwnedSite

describe("主站和共享号池", () => {
  for (const mode of ["newapi", "sub2api", "dual"]) {
    for (const kind of ["newapi", "sub2api", "custom"]) {
      it(`${mode} + ${kind} 号池`, () => {
        const pool = { ...primary, id: 7, site_kind: kind, site_role: "pool" as const }
        const sites = mode === "sub2api" ? [pool] : [pool, primary]
        const capabilities = { sub2api_configured: mode !== "newapi", sub2api_connected: false, newapi_primary_site_id: 7 } as SystemCapabilities
        const options = workspaceInstances(sites, capabilities)
        expect(options.dual).toBe(mode === "dual")
        expect(options.showOverview).toBe(false)
        const enabled = workspaceInstances(sites, { ...capabilities, show_instance_overview: true })
        for (const main of [true, false]) {
          expect(workspaceRouteAvailable("/overview", main, enabled.showOverview)).toBe(mode === "dual")
          expect(workspaceRouteAvailable("/Overview/", main, options.showOverview)).toBe(false)
        }
        expect(options.newapi.map(s => s.id)).toEqual(mode === "sub2api" ? [] : [2])
        expect(resolveWorkspaceID("site:7", sites, capabilities)).toBe(mode === "newapi" ? "site:2" : "main")
        expect(resolveWorkspaceID("main", sites, capabilities)).toBe(mode === "newapi" ? "site:2" : "main")
        expect(resolveWorkspaceID("site:2", sites, capabilities)).toBe(mode === "sub2api" ? "main" : "site:2")
      })
    }
  }
  it("禁用站点和旧号池不进入主站列表", () => {
    expect(resolveWorkspaceID("main", [{ ...primary, enabled: false }, { ...primary, id: 8, site_role: "", name: "NewAPI 号池" }])).toBe("unconfigured")
    expect(workspaceRouteAvailable("/autopilot", false)).toBe(true)
    expect(workspaceRouteAvailable("/scheduler", false)).toBe(false)
    expect(workspaceRouteAvailable("/overview", false)).toBe(false)
    expect(workspaceRouteAvailable("/overview", true)).toBe(false)
    expect(workspaceRouteAvailable("/pools", false)).toBe(true)
  })
})
