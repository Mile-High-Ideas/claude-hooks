import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { Alert, AlertDescription } from "@/components/ui/alert"
import { Skeleton } from "@/components/ui/skeleton"
import { errorText, fetchText } from "@/lib/api"
import { cloudLogURL } from "@/lib/cloud"
import { stripAnsi } from "@/lib/format"

const POLL_MS = 3000

/** The end of a cloud run's log, read again while the run goes on. */
export function CloudLog({ id, live }: { id: string; live: boolean }) {
  const [text, setText] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const ref = useRef<HTMLPreElement>(null)
  // Follow the log only for someone who has not scrolled up to read it.
  const atEnd = useRef(true)

  useEffect(() => {
    const stop = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const read = async () => {
      try {
        const next = await fetchText(cloudLogURL(id), null, stop.signal)
        if (stop.signal.aborted) return
        setText(stripAnsi(next))
        setError(null)
      } catch (cause) {
        if (stop.signal.aborted) return
        setError(errorText(cause))
      }
      if (live) timer = setTimeout(read, POLL_MS)
    }
    void read()
    return () => {
      stop.abort()
      clearTimeout(timer)
    }
  }, [id, live])

  useLayoutEffect(() => {
    if (text !== null && atEnd.current && ref.current)
      ref.current.scrollTop = ref.current.scrollHeight
  }, [text])

  if (error)
    return (
      <Alert variant="destructive">
        <AlertDescription>Could not read the log ({error}).</AlertDescription>
      </Alert>
    )
  if (text === null) return <Skeleton className="h-40 w-full" />
  return (
    <pre
      ref={ref}
      aria-label="Log"
      onScroll={({ currentTarget: at }) => {
        atEnd.current = at.scrollHeight - at.scrollTop - at.clientHeight < 40
      }}
      className="min-h-0 flex-1 overflow-auto rounded-lg bg-muted p-3 font-mono text-xs wrap-anywhere whitespace-pre-wrap"
    >
      {text || "Nothing yet."}
    </pre>
  )
}
