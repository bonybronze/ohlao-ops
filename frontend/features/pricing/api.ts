import { apiFetch } from "@/lib/api"
import type { SystemConfigResponse } from "@/lib/api-types"

export interface GlobalExchangeRatesInput {
  defaultQuotaCNY: number
  localQuotaCNY: number
  officialUSDCNY: number
}

export async function saveGlobalExchangeRates(
  rates: GlobalExchangeRatesInput,
): Promise<void> {
  const current = await apiFetch<SystemConfigResponse>("/settings/config")
  await apiFetch("/settings/config", {
    method: "PUT",
    body: JSON.stringify({
      ...current.config,
      accounting: {
        ...current.config.accounting,
        defaultQuotaCNYRate: rates.defaultQuotaCNY,
        localQuotaCNYRate: rates.localQuotaCNY,
        officialUSDCNYRate: rates.officialUSDCNY,
      },
    }),
  })
}

export function updateChannelQuotaRate(
  channelID: number,
  quotaCNYRate: number,
): Promise<unknown> {
  return apiFetch(`/channels/${channelID}`, {
    method: "PUT",
    body: JSON.stringify({ quota_cny_rate: quotaCNYRate }),
  })
}
