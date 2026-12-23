import { useCallback, useEffect, useState } from "react"

import { errorText, fetchState } from "@/lib/api"
import type { QueueState } from "@/lib/types"

const POLL_MS = 2000

/** Polls the queue. patch shows a change at once, until the next poll. */
export function useQueueState(window: number | null) {
  const [state, setState] = useState<QueueState | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const stop = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      try {
        const next = await fetchState(window, stop.signal)
        if (stop.signal.aborted) return
        setState(next)
        setError(null)
      } catch (cause) {
        if (stop.signal.aborted) return
        setError(errorText(cause))
      }
      timer = setTimeout(poll, POLL_MS)
    }
    void poll()
    return () => {
      stop.abort()
      clearTimeout(timer)
    }
  }, [window])

  const patch = useCallback((change: (state: QueueState) => QueueState) => {
    setState((last) => last && change(last))
  }, [])

  return { state, error, patch }
}
