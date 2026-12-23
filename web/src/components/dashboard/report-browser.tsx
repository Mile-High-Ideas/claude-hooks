import { RefreshCwIcon } from "lucide-react"
import { useState } from "react"

import { CutText } from "@/components/dashboard/cut-text"
import { Hint } from "@/components/dashboard/hint"
import { ReportFileView } from "@/components/dashboard/report-file-view"
import { StepDot } from "@/components/dashboard/step-dot"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Skeleton } from "@/components/ui/skeleton"
import { fileSize } from "@/lib/format"
import { allFiles, firstFile, missingReports } from "@/lib/reports"
import type { ReportGroup, ReportListing, Run } from "@/lib/types"

function GroupFiles({
  group,
  current,
  onPick,
}: {
  group: ReportGroup
  current: string | undefined
  onPick: (path: string) => void
}) {
  // A part of a split run has its folder before the check's.
  const relative = (path: string) => {
    const at = `/${path}`.indexOf(`/${group.name}/`)
    return at < 0 ? path : path.slice(at + group.name.length + 1)
  }
  return (
    <div className="flex flex-col pb-2">
      <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium">
        <StepDot
          result={group.findings ? "failed" : "passed"}
          label={group.findings ? "wrote findings" : "no findings"}
        />
        {group.name}
      </div>
      {group.files.map((file) => (
        <Button
          key={file.path}
          variant={file.path === current ? "secondary" : "ghost"}
          size="xs"
          aria-current={file.path === current}
          onClick={() => onPick(file.path)}
          className="justify-between gap-2 font-normal"
        >
          {/* Cut at the start: the end of a path is what tells files apart. */}
          <CutText
            text={relative(file.path)}
            focusable={false}
            className="text-left [direction:rtl]"
          />
          <span className="font-mono text-muted-foreground">
            {fileSize(file.size)}
          </span>
        </Button>
      ))}
    </div>
  )
}

/** The files and the open one. wanted is what was asked for as it opened. */
function Browser({
  listing,
  wanted,
}: {
  listing: ReportListing
  wanted: string | null
}) {
  // Kept as files keep arriving, so that the open report does not change.
  const [picked, setPicked] = useState(
    () => firstFile(listing, wanted)?.path ?? null
  )
  const file =
    allFiles(listing).find((f) => f.path === picked) ??
    firstFile(listing, wanted)
  if (!file)
    return (
      <Empty>
        <EmptyDescription>The report folder is empty.</EmptyDescription>
      </Empty>
    )
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 sm:flex-row">
      <ScrollArea className="max-h-48 shrink-0 sm:max-h-none sm:w-64 [&_[data-slot=scroll-area-viewport]>div]:block!">
        {listing.groups.map((group) => (
          <GroupFiles
            key={group.name}
            group={group}
            current={file.path}
            onPick={setPicked}
          />
        ))}
        {listing.truncated && (
          <p className="p-2 text-xs text-muted-foreground">
            Only the first 2000 files are listed.
          </p>
        )}
      </ScrollArea>
      <ReportFileView key={file.path} runId={listing.runId} file={file} />
    </div>
  )
}

/** A run's analysis-reports folder: each check's findings and artifacts. */
export function ReportBrowser({
  run,
  running,
  wanted,
  listing,
  error,
  onRefresh,
}: {
  run: Run
  running: boolean
  wanted: string | null
  listing: ReportListing | null
  error: string | null
  onRefresh: () => void
}) {
  if (!listing && error)
    return (
      <Alert variant="destructive">
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    )
  if (!listing) return <Skeleton className="h-40 w-full" />
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex items-center gap-2">
        <Hint text="Look for new files">
          <Button
            variant="outline"
            size="icon-xs"
            aria-label="Refresh the file list"
            onClick={onRefresh}
          >
            <RefreshCwIcon />
          </Button>
        </Hint>
        <p className="font-mono text-xs wrap-anywhere text-muted-foreground select-all">
          {listing.dir}
        </p>
      </div>
      {listing.exists ? (
        <Browser key={wanted} listing={listing} wanted={wanted} />
      ) : (
        <Empty>
          <EmptyDescription>{missingReports(run, running)}</EmptyDescription>
        </Empty>
      )}
    </div>
  )
}
