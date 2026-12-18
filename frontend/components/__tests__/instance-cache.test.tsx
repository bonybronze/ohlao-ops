import { act, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { RequestInstanceContext } from "@/lib/instance-scope"
import { resetQuerySnapshotCache, useChannels } from "@/lib/queries"

function Channels() {
  const { data } = useChannels()
  return <div>{data?.[0]?.name || "loading"}</div>
}

afterEach(() => { vi.unstubAllGlobals(); resetQuerySnapshotCache() })

it("isolates simultaneous reads, late results and warm caches across instance changes", async () => {
  const requests: string[] = []
  let finish!: () => void
  const delayed = new Promise<void>(resolve => { finish = resolve })
  vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit) => {
    const owner = new Headers(init.headers).get("X-OPS-Instance")!
    requests.push(owner)
    if (owner === "main") await delayed
    return Response.json({ data: [{ id: 1, name: owner }] })
  }))
  const tree = (value: string) => <RequestInstanceContext.Provider value={value}><Channels /></RequestInstanceContext.Provider>
  const { rerender } = render(tree("pending"))
  expect(requests).toEqual([])
  rerender(tree("main"))
  await waitFor(() => expect(requests).toEqual(["main"]))
  rerender(tree("site:7"))
  expect(await screen.findByText("site:7")).toBeInTheDocument()
  await act(async () => { finish(); await delayed })
  expect(screen.queryByText("main")).toBeNull()
  rerender(tree("main"))
  expect(screen.queryByText("site:7")).toBeNull()
  expect(await screen.findByText("main")).toBeInTheDocument()
})
