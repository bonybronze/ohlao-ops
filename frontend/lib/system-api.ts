import { apiFetch } from "@/lib/api"
import type { AppVersion, MainInstanceTestResult } from "@/lib/api-types"

export interface MainInstanceConfigPayload {
  display_name: string
  api_base_url: string
  admin_api_key: string
  clear_admin_api_key: boolean
  database_dsn: string
  clear_database_dsn: boolean
  database_host: string
  database_port: number
}

export function checkAppVersion(): Promise<AppVersion> {
  return apiFetch<AppVersion>("/version?force=1")
}

export function testMainInstanceConnection(
  payload: MainInstanceConfigPayload,
): Promise<MainInstanceTestResult> {
  return apiFetch<MainInstanceTestResult>("/instances/main/test-connection", {
    method: "POST",
    body: JSON.stringify(payload),
  })
}

export function saveMainInstanceConfig(
  payload: MainInstanceConfigPayload,
): Promise<unknown> {
  return apiFetch("/instances/main/config", {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}
