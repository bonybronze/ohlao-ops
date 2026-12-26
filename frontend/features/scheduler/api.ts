import { apiFetch } from "@/lib/api"
import type {
  OHLaoAutopilotOverview,
  OHLaoRateGuardExemptionUpdate,
  OHLaoSchedulerActiveUpdate,
  OHLaoSchedulerPriorityUpdate,
  OHLaoSchedulerScheduleUpdate,
} from "@/lib/api-types"

export function fetchAutopilotOverview(): Promise<OHLaoAutopilotOverview> {
  return apiFetch<OHLaoAutopilotOverview>("/ohlao/autopilot/overview")
}

export function patchSchedulerAccountPriority(
  accountID: number,
  priority: number,
  reason = "manual priority update from OPS",
): Promise<OHLaoSchedulerPriorityUpdate> {
  return apiFetch<OHLaoSchedulerPriorityUpdate>(
    `/ohlao/scheduler/accounts/${accountID}/priority`,
    {
      method: "PATCH",
      body: JSON.stringify({ priority, reason }),
    },
  )
}

export function patchSchedulerAccountActive(
  accountID: number,
  active: boolean,
  reason?: string,
): Promise<OHLaoSchedulerActiveUpdate> {
  return apiFetch<OHLaoSchedulerActiveUpdate>(
    `/ohlao/scheduler/accounts/${accountID}/active`,
    {
      method: "PATCH",
      body: JSON.stringify({
        active,
        reason: reason ?? `manual ${active ? "enable" : "disable"} from OPS`,
      }),
    },
  )
}

export function toggleSchedulerAccountSchedule(
  accountID: number,
  resume: boolean,
  reason?: string,
): Promise<OHLaoSchedulerScheduleUpdate> {
  return apiFetch<OHLaoSchedulerScheduleUpdate>(
    `/ohlao/scheduler/accounts/${accountID}/${resume ? "resume" : "pause"}`,
    {
      method: "POST",
      body: JSON.stringify({
        reason: reason ?? `manual ${resume ? "resume" : "pause"} from OPS`,
      }),
    },
  )
}

export function patchSchedulerRateGuardExemption(
  accountID: number,
  exempt: boolean,
  reason = "manual account exemption from OPS",
): Promise<OHLaoRateGuardExemptionUpdate> {
  return apiFetch<OHLaoRateGuardExemptionUpdate>(
    `/ohlao/scheduler/accounts/${accountID}/rate-guard-exemption`,
    {
      method: "PATCH",
      body: JSON.stringify({ exempt, reason }),
    },
  )
}

export function updateAutopilotGroupContract(
  groupID: number,
  payload: { group_name: string; platform: string; priority_order_locked: boolean },
): Promise<unknown> {
  return apiFetch(`/ohlao/autopilot/contracts/${groupID}`, {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}

export function verifyUpstreamGroupStatus(): Promise<{
  failed: number
  channels: Array<{ channel_name: string; group_count: number; error?: string }>
}> {
  return apiFetch("/ohlao/upstream-status/verify", { method: "POST" })
}

export function deleteSchedulerAccount(accountID: number): Promise<unknown> {
  return apiFetch(`/ohlao/scheduler/accounts/${accountID}/delete`, {
    method: "POST",
  })
}
