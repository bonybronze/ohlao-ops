import { apiFetch } from "@/lib/api"
import type { SecurityOverviewResponse, SecurityPolicy } from "@/lib/api-types"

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
