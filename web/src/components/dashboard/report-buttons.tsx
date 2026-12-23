import { Hint } from "@/components/dashboard/hint"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { stepReport } from "@/lib/reports"
import { shownName } from "@/lib/runs"
import type { ReportListing } from "@/lib/types"

/** Opens a step's report once it is written, red when it wrote findings. */
export function StepReportButton({
  step,
  listing,
  onOpen,
}: {
  step: { name: string; label?: string }
  listing: ReportListing | null
  onOpen: (path: string) => void
}) {
  const report = stepReport(listing, step.name)
  if (!report) return null
  const what = `${report.findings ? "findings and " : ""}full report`
  return (
    <Hint text={`${shownName(step)}: ${what}`}>
      <Button
        variant={report.findings ? "destructive" : "outline"}
        size="xs"
        aria-label={`Report for ${shownName(step)}`}
        onClick={() => onOpen(report.folder)}
      >
        report
      </Button>
    </Hint>
  )
}

/** The checks of a finished run that wrote findings. */
export function FindingsList({
  listing,
  onOpen,
}: {
  listing: ReportListing | null
  onOpen: (path: string) => void
}) {
  if (!listing) return <Skeleton className="h-6 w-48" />
  if (!listing.exists)
    return (
      <p className="text-muted-foreground">
        Report folder is gone (worktree removed or cleaned).
      </p>
    )
  const found = listing.groups.filter((g) => g.findings)
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-muted-foreground">
        {found.length ? "Findings:" : "No check wrote findings."}
      </span>
      {found.map((group) => (
        <Button
          key={group.name}
          variant="destructive"
          size="xs"
          onClick={() => onOpen(group.files[0]?.path ?? group.name)}
        >
          {group.name}
        </Button>
      ))}
    </div>
  )
}
