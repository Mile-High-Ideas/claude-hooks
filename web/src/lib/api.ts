import type { QueueState, ReportListing } from "@/lib/types"

async function checked(response: Response): Promise<Response> {
  if (response.ok) return response
  const text = (await response.text()).trim()
  throw new Error(text || `HTTP ${response.status}`)
}

/** window is how many runs the statistics cover; null takes the server's. */
export async function fetchState(
  window: number | null,
  signal: AbortSignal
): Promise<QueueState> {
  const query = window === null ? "" : `?window=${window}`
  const response = await fetch(`/api/state${query}`, {
    cache: "no-store",
    signal,
  })
  return (await checked(response)).json()
}

export async function fetchListing(
  id: string,
  signal?: AbortSignal
): Promise<ReportListing> {
  const response = await fetch(
    `/api/runs/reports?id=${encodeURIComponent(id)}`,
    { cache: "no-store", signal }
  )
  return (await checked(response)).json()
}

export async function fetchChangelog(signal: AbortSignal): Promise<string> {
  const response = await fetch("/api/changelog", { cache: "no-store", signal })
  return (await checked(response)).text()
}

/** Reads a report, or only its last tailBytes. */
export async function fetchText(
  url: string,
  tailBytes: number | null,
  signal: AbortSignal
): Promise<string> {
  const response = await fetch(url, {
    cache: "no-store",
    headers: tailBytes === null ? {} : { Range: `bytes=-${tailBytes}` },
    signal,
  })
  return (await checked(response)).text()
}

export async function post(path: string, body: object): Promise<void> {
  await checked(
    await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    })
  )
}

export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
