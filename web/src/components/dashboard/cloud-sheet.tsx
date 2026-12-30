import { useState } from "react"

import { CloudBadges } from "@/components/dashboard/cloud-badges"
import { CloudLog } from "@/components/dashboard/cloud-log"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { RepoTag } from "@/components/dashboard/run-badges"
import { RunTimeline } from "@/components/dashboard/run-timeline"
import { SidePanel } from "@/components/dashboard/side-panel"
import { StepList } from "@/components/dashboard/step-list"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import { Progress } from "@/components/ui/progress"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { cloudAbout } from "@/lib/cloud"
import { clock, duration } from "@/lib/format"
import { progress } from "@/lib/runs"
import type { CloudRun } from "@/lib/types"

/** Its report files stay in the session. */
const noReport = () => {}

function summary({ run }: CloudRun): string {
  if (run.state === "finished") {
    const how = run.exitCode === 0 ? "Committed" : "Failed"
    const took = `${how} at ${clock(run.finishedAt)} after ${duration(run.runMs)}`
    return run.failure ? `${took}: ${run.failure}` : took
  }
  if (run.state === "waiting") return "Waiting for a slot in its session"
  const { done, total } = progress(run)
  return `${done} of about ${total} steps · running for ${duration(run.elapsedMs)}`
}

function Summary({ cloud }: { cloud: CloudRun }) {
  const { run, sessionUrl } = cloud
  return (
    <div className="flex flex-col gap-3 px-4">
      <div className="flex flex-wrap gap-1.5">
        <RepoTag repo={run.repo} />
        <CloudBadges cloud={cloud} />
      </div>
      {run.state === "running" && (
        <Progress
          value={progress(run).percent}
          aria-label={cloudAbout(cloud)}
        />
      )}
      <p className="text-xs text-muted-foreground">
        {summary(cloud)}. A cloud session's run can only be watched from here.
      </p>
      {sessionUrl && (
        <Button asChild variant="outline" size="sm" className="self-start">
          <a href={sessionUrl} target="_blank" rel="noopener noreferrer">
            Open the session
          </a>
        </Button>
      )}
    </div>
  )
}

function CloudTabs({ cloud }: { cloud: CloudRun }) {
  const { run } = cloud
  const running = run.state === "running"
  const [picked, setPicked] = useState<string | null>(null)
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
        <TabsTrigger value="log">Log</TabsTrigger>
      </TabsList>
      {running && (
        <TabsContent value="checks" className="min-h-0 overflow-y-auto">
          <StepList run={run} listing={null} onOpenReport={noReport} readOnly />
        </TabsContent>
      )}
      <TabsContent value="timeline" className="min-h-0 overflow-y-auto">
        <RunTimeline
          run={run}
          nowMs={run.state === "finished" ? null : cloud.asOf}
          listing={null}
          onOpenReport={noReport}
        />
      </TabsContent>
      <TabsContent value="log" className="flex min-h-0 flex-col">
        <CloudLog id={cloud.id} live={run.state !== "finished"} />
      </TabsContent>
    </Tabs>
  )
}

/** Everything the page knows about one cloud run. */
export function CloudSheet({
  id,
  name,
  open,
  onOpenChange,
}: {
  id: string
  name: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { state } = useDashboard()
  const cloud = state.cloud?.runs.find((r) => r.id === id)
  const about = [cloud?.run.branch, cloud?.run.subject].filter(Boolean)
  return (
    <SidePanel
      open={open}
      onOpenChange={onOpenChange}
      title={name}
      description={about.join(" · ") || "No branch or subject yet"}
    >
      {cloud ? (
        <>
          <Summary cloud={cloud} />
          <CloudTabs key={id} cloud={cloud} />
        </>
      ) : (
        <Empty>
          <EmptyDescription>
            This cloud run is no longer in the inbox.
          </EmptyDescription>
        </Empty>
      )}
    </SidePanel>
  )
}
