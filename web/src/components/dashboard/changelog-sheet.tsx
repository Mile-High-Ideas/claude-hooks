import { useEffect, useState } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { SidePanel } from "@/components/dashboard/side-panel"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Skeleton } from "@/components/ui/skeleton"
import { errorText, fetchChangelog } from "@/lib/api"
import { parseChangelog, type ChangelogBlock } from "@/lib/changelog"

/** Text with `code` in it. */
function Inline({ text }: { text: string }) {
  return text.split(/`([^`]+)`/).map((part, i) =>
    i % 2 ? (
      // oxlint-disable-next-line react/no-array-index-key -- the parts never move
      <code key={i} className="rounded-sm bg-muted px-1 font-mono text-xs">
        {part}
      </code>
    ) : (
      part
    )
  )
}

function Block({ block }: { block: ChangelogBlock }) {
  switch (block.kind) {
    case "version":
      return (
        <h3 className="mt-5 font-medium first:mt-0">
          <Inline text={block.text} />
        </h3>
      )
    case "heading":
      return (
        <h4 className="mt-2 text-xs text-muted-foreground">{block.text}</h4>
      )
    case "list":
      return (
        <ul className="ml-4 flex list-disc flex-col gap-1">
          {block.items.map((item) => (
            <li key={item}>
              <Inline text={item} />
            </li>
          ))}
        </ul>
      )
    default:
      return (
        <p>
          <Inline text={block.text} />
        </p>
      )
  }
}

function Changelog() {
  const [blocks, setBlocks] = useState<ChangelogBlock[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const stop = new AbortController()
    fetchChangelog(stop.signal)
      .then((markdown) => setBlocks(parseChangelog(markdown)))
      .catch((cause) => {
        if (!stop.signal.aborted) setError(errorText(cause))
      })
    return () => stop.abort()
  }, [])

  if (error)
    return (
      <Alert variant="destructive">
        <AlertDescription>
          Cannot load the changelog ({error}).
        </AlertDescription>
      </Alert>
    )
  if (!blocks) return <Skeleton className="h-64 w-full" />
  return (
    <div className="flex flex-col gap-1">
      {blocks.map((block, i) => (
        // oxlint-disable-next-line react/no-array-index-key -- the blocks never move
        <Block key={i} block={block} />
      ))}
    </div>
  )
}

/** What changed, up to the running version. */
export function ChangelogSheet({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { state } = useDashboard()
  return (
    <SidePanel
      open={open}
      onOpenChange={onOpenChange}
      narrow
      title="Changelog"
      description={
        <>
          Server {state.version.running || "unknown"} · page {__PAGE_VERSION__}
        </>
      }
    >
      <ScrollArea className="min-h-0 flex-1 px-4 pb-4">
        <Changelog />
      </ScrollArea>
    </SidePanel>
  )
}
