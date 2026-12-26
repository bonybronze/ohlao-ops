import { useApi } from "@/lib/query-engine"
import type {
  AccountingSourceStatus,
  AppVersion,
  CaptchaConfig,
  MainInstanceConfig,
  MonitorLog,
  NotificationChannel,
  NotificationLogPage,
  SystemBackupStatus,
  SystemCapabilities,
  SystemConfigResponse,
} from "@/lib/api-types"

export function useAppVersion() {
  return useApi<AppVersion>("/version", false)
}

export function useSystemCapabilities() {
  return useApi<SystemCapabilities>("/system/capabilities", { staleTimeMs: 60_000 })
}

export function useSystemBackupStatus(enabled = true) {
  return useApi<SystemBackupStatus>(enabled ? "/settings/backup/status" : null, { staleTimeMs: 120_000 })
}

export function useMainInstanceConfig(enabled = true) {
  return useApi<MainInstanceConfig>(enabled ? "/instances/main/config" : null, false)
}

export function useMonitorLogs(limit = 360, channelID?: number, enabled = true) {
  const q = new URLSearchParams()
  q.set("limit", String(limit))
  if (channelID != null) q.set("channel_id", String(channelID))
  return useApi<MonitorLog[]>(enabled ? `/monitor-logs?${q.toString()}` : null, { staleTimeMs: 25_000 })
}

export function useNotificationChannels() {
  return useApi<NotificationChannel[]>("/notifications/channels", { staleTimeMs: 60_000 })
}

export function useNotificationLogs(page = 1, pageSize = 20, enabled = true) {
  return useApi<NotificationLogPage>(
    enabled ? `/notifications/logs?page=${page}&page_size=${pageSize}` : null,
    { staleTimeMs: 45_000 },
  )
}

export function useCaptchaConfigs(enabled = true) {
  return useApi<CaptchaConfig[]>(enabled ? "/captcha-configs" : null, { staleTimeMs: 60_000 })
}

export function useSystemConfig() {
  // Settings are edited locally. Do not let the global dashboard refresh overwrite
  // an in-progress form; save/apply already trigger an explicit refetch.
  return useApi<SystemConfigResponse>("/settings/config", false)
}

export function useAccountingSourceStatus(enabled = true) {
  return useApi<AccountingSourceStatus>(enabled ? "/settings/accounting-source" : null, { staleTimeMs: 60_000 })
}
