import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Empty, EmptyContent, EmptyDescription } from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { errorText, fetchText } from "@/lib/api"
import { fileSize, stripAnsi } from "@/lib/format"
import { fileURL, TEXT_TAIL_BYTES } from "@/lib/reports"
import type { ReportFile } from "@/lib/types"

function isTail(file: ReportFile): boolean {
  return file.kind === "text" && file.size > TEXT_TAIL_BYTES
}

/** A text report, read once, so that what someone reads never jumps. */
function TextFile({ url, tail }: { url: string; tail: boolean }) {
  const [text, setText] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const ref = useRef<HTMLPreElement>(null)

  useEffect(() => {
    const stop = new AbortController()
    fetchText(url, tail ? TEXT_TAIL_BYTES : null, stop.signal)
      .then((read) => setText(stripAnsi(read)))
      .catch((cause) => {
        if (!stop.signal.aborted) setError(errorText(cause))
      })
    return () => stop.abort()
  }, [url, tail])

  // Failures summarize at the end of a run's output.
  useLayoutEffect(() => {
    if (tail && text !== null && ref.current)
      ref.current.scrollTop = ref.current.scrollHeight
  }, [tail, text])

  if (error)
    return (
      <Alert variant="destructive">
        <AlertDescription>Could not read the file ({error}).</AlertDescription>
      </Alert>
    )
  if (text === null) return <Skeleton className="h-40 w-full" />
  return (
    <pre
      ref={ref}
      className="min-h-0 flex-1 overflow-auto rounded-lg bg-muted p-3 font-mono text-xs wrap-anywhere whitespace-pre-wrap"
    >
      {text}
    </pre>
  )
}

function Preview({ url, file }: { url: string; file: ReportFile }) {
  switch (file.kind) {
    case "text":
      return <TextFile url={url} tail={isTail(file)} />
    case "image":
      return (
        <div className="min-h-0 flex-1 overflow-auto">
          <img src={url} alt={file.path} className="mx-auto max-w-full" />
        </div>
      )
    case "video":
      return (
        // oxlint-disable-next-line jsx-a11y/media-has-caption -- a test recording has none
        <video src={url} controls className="min-h-0 w-full flex-1" />
      )
    case "html":
      return (
        <iframe
          src={url}
          sandbox="allow-scripts allow-popups"
          title={file.path}
          className="w-full flex-1 rounded-lg border bg-white"
        />
      )
    default:
      return (
        <Empty>
          <EmptyDescription>No preview for this file.</EmptyDescription>
          <EmptyContent>
            <Button asChild variant="outline" size="sm">
              <a href={url} download>
                Download it
              </a>
            </Button>
          </EmptyContent>
        </Empty>
      )
  }
}

export function ReportFileView({
  runId,
  file,
}: {
  runId: string
  file: ReportFile
}) {
  const url = fileURL(runId, file.path)
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-x-3 text-xs">
        <span className="font-mono wrap-anywhere">{file.path}</span>
        <span className="text-muted-foreground">
          {fileSize(file.size)}
          {isTail(file) && ` · showing the last ${fileSize(TEXT_TAIL_BYTES)}`}
        </span>
        <Button asChild variant="link" size="xs">
          <a href={url} target="_blank" rel="noopener">
            Open in new tab
          </a>
        </Button>
      </div>
      <Preview url={url} file={file} />
    </div>
  )
}
