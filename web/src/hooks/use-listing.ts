import { useCallback, useEffect, useState } from "react"

import { errorText, fetchListing } from "@/lib/api"
import type { ReportListing } from "@/lib/types"

const REFRESH_MS = 5000

interface Result {
  runId: string
  listing: ReportListing | null
  error: string | null
}

/**
 * A run's report files: read once, or every few seconds while live, since a
 * running commit is still writing them. runId is null for a run without any.
 */
export function useListing(runId: string | null, live: boolean) {
  const [result, setResult] = useState<Result | null>(null)
  const [reloads, setReloads] = useState(0)

  useEffect(() => {
    if (runId === null) return
    const stop = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const load = async () => {
      try {
        const listing = await fetchListing(runId, stop.signal)
        if (stop.signal.aborted) return
        setResult({ runId, listing, error: null })
      } catch (cause) {
        if (stop.signal.aborted) return
        const error = errorText(cause)
        setResult((last) => ({
          runId,
          listing: last?.runId === runId ? last.listing : null,
          error,
        }))
      }
      if (live) timer = setTimeout(load, REFRESH_MS)
    }
    void load()
    return () => {
      stop.abort()
      clearTimeout(timer)
    }
    // oxlint-disable-next-line react/exhaustive-effect-dependencies -- reloads asks for it again
  }, [runId, live, reloads])

  const reload = useCallback(() => setReloads((n) => n + 1), [])
  const current = result?.runId === runId ? result : null
  return {
    listing: current?.listing ?? null,
    error: current?.error ?? null,
    reload,
  }
}
