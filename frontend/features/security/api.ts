import { apiFetch } from "@/lib/api"
import type { OperationAuditLogPage, SecurityOverviewResponse, SecurityPolicy } from "@/lib/api-types"

export function scanSecurityOverview(
  windowKey: string,
  notify: boolean,
): Promise<SecurityOverviewResponse> {
  return apiFetch<SecurityOverviewResponse>("/ohlao/security/scan", {
    method: "POST",
    body: JSON.stringify({ window: windowKey, notify }),
  })
}

export function ackSecurityEvent(
  eventID: number,
  acknowledged: boolean,
): Promise<unknown> {
  return apiFetch(`/ohlao/security/events/${eventID}/ack`, {
    method: "POST",
    body: JSON.stringify({ acknowledged }),
  })
}

export function updateSecurityPolicy(
  policy: SecurityPolicy,
): Promise<SecurityPolicy> {
  return apiFetch<SecurityPolicy>("/ohlao/security/policy", {
    method: "PUT",
    body: JSON.stringify(policy),
  })
}

export function fetchOperationAuditLogs(params: {
  page?: number
  pageSize?: number
  action?: string
  status?: string
  actor?: string
  q?: string
}): Promise<OperationAuditLogPage> {
  const qs = new URLSearchParams()
  if (params.page) qs.set("page", String(params.page))
  if (params.pageSize) qs.set("page_size", String(params.pageSize))
  if (params.action) qs.set("action", params.action)
  if (params.status) qs.set("status", params.status)
  if (params.actor) qs.set("actor", params.actor)
  if (params.q) qs.set("q", params.q)
  const suffix = qs.toString() ? `?${qs.toString()}` : ""
  return apiFetch<OperationAuditLogPage>(`/security/audit-logs${suffix}`)
}
