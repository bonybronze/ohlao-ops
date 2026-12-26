import { apiFetch } from "@/lib/api"
import type {
  AggregatedUpstreamModel,
  EnrichedUpstreamModelOffer,
  GroupsResponse,
  ModelPlazaDiffSummary,
  UpstreamModelChangeItem,
} from "./types"

export function fetchModelPlazaGroups(
  channelID?: string,
  signal?: AbortSignal,
): Promise<GroupsResponse> {
  const query = channelID ? `?channel_id=${channelID}` : ""
  return apiFetch<GroupsResponse>(`/ohlao/upstream-models/groups${query}`, { signal })
}

export function fetchModelPlazaChanges(
  params: URLSearchParams,
  signal?: AbortSignal,
): Promise<{
  items: UpstreamModelChangeItem[]
  total: number
  counts?: ModelPlazaDiffSummary
}> {
  return apiFetch(`/ohlao/upstream-models/changes?${params.toString()}`, { signal })
}

export function fetchModelPlazaAggregated(
  params: URLSearchParams,
  signal?: AbortSignal,
): Promise<{
  items: AggregatedUpstreamModel[]
  total: number
}> {
  return apiFetch(`/ohlao/upstream-models/aggregated?${params.toString()}`, { signal })
}

export function fetchModelPlazaOffers(
  params: URLSearchParams,
  signal?: AbortSignal,
): Promise<{
  items: EnrichedUpstreamModelOffer[]
  total: number
}> {
  return apiFetch(`/ohlao/upstream-models?${params.toString()}`, { signal })
}

export function syncModelPlazaChannels(
  targetChannelIDs?: number[],
  fallbackChannelID?: string,
): Promise<{
  ok: number
  failed: number
  saved: number
  elapsed: string
  diff?: ModelPlazaDiffSummary
  items: Array<{ channel_name: string; models: number; error?: string }>
}> {
  const idsParam =
    targetChannelIDs && targetChannelIDs.length > 0
      ? `?channel_ids=${targetChannelIDs.join(",")}`
      : fallbackChannelID
        ? `?channel_ids=${fallbackChannelID}`
        : ""
  return apiFetch(`/ohlao/upstream-models/sync${idsParam}`, { method: "POST" })
}
