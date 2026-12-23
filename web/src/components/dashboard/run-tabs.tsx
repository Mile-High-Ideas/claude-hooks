import { useState } from "react"

import { FindingsList } from "@/components/dashboard/report-buttons"
import { ReportBrowser } from "@/components/dashboard/report-browser"
import { RunTimeline } from "@/components/dashboard/run-timeline"
import { StepList } from "@/components/dashboard/step-list"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useListing } from "@/hooks/use-listing"
import type { Found } from "@/lib/selection"

/** The checks, timeline and reports of a run that has started. */
export function RunTabs({
  found,
}: {
  found: Exclude<Found, { kind: "waiting" }>
}) {
  const { state } = useDashboard()
  const { kind, run } = found
  const running = kind === "running"
  const { listing, error, reload } = useListing(
    run.reportDir ? run.id : null,
    running
  )
  const [picked, setPicked] = useState<string | null>(null)
  const [wanted, setWanted] = useState<string | null>(null)

  const openReport = (path: string) => {
    setWanted(path)
    setPicked("reports")
  }
  // The open sheet outlives the run's checks, which only a running run lists.
  const first = running ? "checks" : "timeline"
  const tab = !running && picked === "checks" ? first : (picked ?? first)

  return (
    <Tabs
      value={tab}
      onValueChange={setPicked}
      className="min-h-0 flex-1 px-4 pb-4"
    >
      <TabsList>
        {running && <TabsTrigger value="checks">Checks</TabsTrigger>}
        <TabsTrigger value="timeline">Timeline</TabsTrigger>
        {run.reportDir && <TabsTrigger value="reports">Reports</TabsTrigger>}
      </TabsList>
      {found.kind === "running" && (
        <TabsContent value="checks" className="min-h-0 overflow-y-auto">
          <StepList
            run={found.run}
            listing={listing}
            onOpenReport={openReport}
          />
        </TabsContent>
      )}
      <TabsContent
        value="timeline"
        className="flex min-h-0 flex-col gap-4 overflow-y-auto"
      >
        {!running && run.reportDir && (
          <FindingsList listing={listing} onOpen={openReport} />
        )}
        <RunTimeline
          run={run}
          nowMs={running ? state.generatedAt : null}
          listing={listing}
          onOpenReport={openReport}
        />
      </TabsContent>
      {run.reportDir && (
        <TabsContent value="reports" className="flex min-h-0 flex-col">
          <ReportBrowser
            run={run}
            running={running}
            wanted={wanted}
            listing={listing}
            error={error}
            onRefresh={reload}
          />
        </TabsContent>
      )}
    </Tabs>
  )
}
