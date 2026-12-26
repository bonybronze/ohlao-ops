import { apiFetch } from "@/lib/api"
import type {
  ChannelAPIKeyReveal,
  ChannelKeyProvisionResponse,
  ChannelKeyWorkspaceResponse,
} from "@/lib/api-types"

export function fetchChannelKeyWorkspace(
  channelID: number,
  syncRates: boolean,
  signal?: AbortSignal,
): Promise<ChannelKeyWorkspaceResponse> {
  const suffix = syncRates ? "?sync_rates=1" : ""
  return apiFetch<ChannelKeyWorkspaceResponse>(
    `/channels/${channelID}/keys-workspace${suffix}`,
    { signal },
  )
}

export function revealChannelAPIKey(
  channelID: number,
  keyID: number,
): Promise<ChannelAPIKeyReveal> {
  return apiFetch<ChannelAPIKeyReveal>(
    `/channels/${channelID}/api-keys/${keyID}/reveal`,
    { method: "POST" },
  )
}

export function updateChannelAPIKey(
  channelID: number,
  keyID: number,
  payload: Record<string, unknown>,
): Promise<unknown> {
  return apiFetch(`/channels/${channelID}/api-keys/${keyID}`, {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}

export function provisionChannelAPIKey(
  channelID: number,
  body: Record<string, unknown>,
): Promise<ChannelKeyProvisionResponse> {
  return apiFetch<ChannelKeyProvisionResponse>(
    `/channels/${channelID}/keys-workspace/provision`,
    {
      method: "POST",
      body: JSON.stringify(body),
    },
  )
}

export function syncChannelKeyToSub2API(
  channelID: number,
  keyID: number,
  payload: Record<string, unknown>,
): Promise<{ id: number; name: string }> {
  return apiFetch<{ id: number; name: string }>(
    `/channels/${channelID}/api-keys/${keyID}/sync-to-sub2api`,
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
  )
}

export function deleteChannelAPIKey(
  channelID: number,
  keyID: number,
  payload: { sub2api_action: string; account_ids: number[] },
): Promise<unknown> {
  return apiFetch(`/channels/${channelID}/api-keys/${keyID}/delete`, {
    method: "POST",
    body: JSON.stringify(payload),
  })
}

export function updateWorkspaceAccountGroups(
  channelID: number,
  accountID: number,
  payload: { group_ids: number[]; confirm_mixed_channel_risk: boolean },
): Promise<unknown> {
  return apiFetch(
    `/channels/${channelID}/keys-workspace/accounts/${accountID}/groups`,
    {
      method: "PUT",
      body: JSON.stringify(payload),
    },
  )
}

export function linkChannelKeyToNewAPI(
  channelID: number,
  payload: {
    upstream_key_id: number
    newapi_channel_id: number
    sales_groups: string[]
  },
): Promise<unknown> {
  return apiFetch(`/channels/${channelID}/keys-workspace/newapi-link`, {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}
