import { apiFetch } from "@/lib/api"
import type { OHLaoRateMonitorSnapshot } from "@/lib/api-types"

// Manual reconciliation needs the completed result; page reads show existing
// data immediately and poll only while their background collection is running.
export async function collectRateMonitor(path: string): Promise<OHLaoRateMonitorSnapshot> {
  const deadline = Date.now() + 110_000
  let snapshot = await apiFetch<OHLaoRateMonitorSnapshot>(path, { timeoutMs: 10_000 })
  const pollURL = new URL(path, "http://ops.local")
  pollURL.searchParams.delete("force")
  pollURL.searchParams.delete("recompute")
  pollURL.searchParams.delete("force_token")
  while (snapshot.refreshing) {
    if (Date.now() >= deadline) throw new Error("后台采集尚未完成，可稍后刷新查看结果")
    await new Promise((resolve) => setTimeout(resolve, 1000))
    snapshot = await apiFetch<OHLaoRateMonitorSnapshot>(pollURL.pathname + pollURL.search, { timeoutMs: 10_000 })
  }
  if (snapshot.refresh_error) throw new Error(snapshot.refresh_error)
  if (!snapshot.has_snapshot) throw new Error("尚未获得采集结果，请重试")
  return snapshot
}
