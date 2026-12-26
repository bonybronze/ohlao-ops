import { apiFetch } from "@/lib/api"
import { checkAppVersion } from "@/lib/system-api"
import type { ProxyTestResult } from "./shared"
import type {
  ApplyConfigResult,
  AppVersion,
  SystemBackupCreateResult,
  SystemConfig,
} from "@/lib/api-types"

export { checkAppVersion }

export function deleteNotificationChannel(channelID: number): Promise<unknown> {
  return apiFetch(`/notifications/channels/${channelID}`, { method: "DELETE" })
}

export function testNotificationChannel(
  channelID: number,
): Promise<{ ok: boolean; error?: string }> {
  return apiFetch<{ ok: boolean; error?: string }>(
    `/notifications/channels/${channelID}/test`,
    { method: "POST" },
  )
}

export function deleteCaptchaConfig(configID: number): Promise<unknown> {
  return apiFetch(`/captcha-configs/${configID}`, { method: "DELETE" })
}

export function refreshCaptchaBalance(configID: number): Promise<unknown> {
  return apiFetch(`/captcha-configs/${configID}/refresh-balance`, {
    method: "POST",
  })
}

export function saveSystemConfig(form: SystemConfig): Promise<ApplyConfigResult> {
  return apiFetch<ApplyConfigResult>("/settings/config", {
    method: "PUT",
    body: JSON.stringify(form),
  })
}

export function applySystemConfig(): Promise<ApplyConfigResult> {
  return apiFetch<ApplyConfigResult>("/settings/apply", { method: "POST" })
}

export function testSystemProxy(
  proxy: SystemConfig["proxy"] | Record<string, unknown>,
): Promise<ProxyTestResult> {
  return apiFetch<ProxyTestResult>("/settings/proxy/test", {
    method: "POST",
    body: JSON.stringify(proxy),
  })
}

export function triggerSystemSelfUpdate(
  targetTag: string,
): Promise<NonNullable<AppVersion["update_status"]>> {
  return apiFetch<NonNullable<AppVersion["update_status"]>>(
    "/settings/self-update",
    {
      method: "POST",
      body: JSON.stringify({ target_tag: targetTag }),
    },
  )
}

export function createSystemBackup(): Promise<SystemBackupCreateResult> {
  return apiFetch<SystemBackupCreateResult>("/settings/backup/create", {
    method: "POST",
  })
}
