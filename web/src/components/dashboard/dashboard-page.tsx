import { useCallback, useMemo, useState } from "react"

import { ChangelogSheet } from "@/components/dashboard/changelog-sheet"
import {
  DashboardContext,
  useDashboard,
} from "@/components/dashboard/dashboard-context"
import { CloudSection } from "@/components/dashboard/cloud-section"
import {
  AbandonedSection,
  RecentSection,
} from "@/components/dashboard/ended-sections"
import { PageHeader } from "@/components/dashboard/page-header"
import { RunSheet } from "@/components/dashboard/run-sheet"
import { RunningSection } from "@/components/dashboard/running-section"
import { StatsSheet } from "@/components/dashboard/stats-sheet"
import { WaitingSection } from "@/components/dashboard/waiting-section"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Skeleton } from "@/components/ui/skeleton"
import { useQueueActions } from "@/hooks/use-queue-actions"
import { useQueueState } from "@/hooks/use-queue-state"
import { useStatsWindow } from "@/hooks/use-stats-window"
import type { Selection } from "@/lib/selection"
import type { QueueState, RunRef } from "@/lib/types"

type OpenSheet = "run" | "stats" | "changelog" | null

interface Drag {
  id: string
  /** The queue as the drag began: a poll must not move rows under it. */
  state: QueueState
}

function Lists({
  drag,
  onDragId,
}: {
  drag: Drag | null
  onDragId: (id: string | null) => void
}) {
  const { state, actions } = useDashboard()
  return (
    <>
      <RunningSection
        dragging={drag !== null}
        onSwap={(running) => {
          const waiting = state.waiting.find((w) => w.id === drag?.id)
          onDragId(null)
          if (waiting) void actions.swap(running, waiting)
        }}
      />
      <CloudSection />
      <WaitingSection draggedId={drag?.id ?? null} onDragId={onDragId} />
      <AbandonedSection />
      <RecentSection />
    </>
  )
}

function Unreachable({ error }: { error: string }) {
  return (
    <Alert variant="destructive">
      <AlertTitle>Cannot reach the dashboard server</AlertTitle>
      <AlertDescription>{error}. Retrying.</AlertDescription>
    </Alert>
  )
}

function Loading() {
  return (
    <div aria-label="Loading" role="status" className="flex flex-col gap-3">
      <Skeleton className="h-8 w-48" />
      <Skeleton className="h-16 w-full" />
      <Skeleton className="h-16 w-full" />
    </div>
  )
}

export function DashboardPage() {
  const [window, setWindow] = useStatsWindow()
  const { state: latest, error, patch } = useQueueState(window)
  const { actions, busy, problems, setProblem } = useQueueActions(patch)
  const [sheet, setSheet] = useState<OpenSheet>(null)
  // Kept as the sheet closes, so that it does not empty while it slides out.
  const [selection, setSelection] = useState<Selection | null>(null)
  const [drag, setDrag] = useState<Drag | null>(null)

  const openRun = useCallback((run: Selection) => {
    const { repoKey, name, finishedId, cloudId } = run
    setSelection({ repoKey, name, finishedId, cloudId })
    setSheet("run")
  }, [])

  const state = drag?.state ?? latest
  const value = useMemo(
    () =>
      state && {
        state,
        actions,
        busy,
        problems,
        dismissProblem: (run: RunRef) => setProblem(run, null),
        openRun,
      },
    [state, actions, busy, problems, setProblem, openRun]
  )
  const closeSheet = (open: boolean) => {
    if (!open) setSheet(null)
  }
  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-6 px-4 py-6">
      {error && <Unreachable error={error} />}
      {!value && !error && <Loading />}
      {value && latest && (
        <DashboardContext value={value}>
          <PageHeader
            onChangelog={() => setSheet("changelog")}
            onStats={() => setSheet("stats")}
          />
          <Lists
            drag={drag}
            onDragId={(id) =>
              setDrag(id === null ? null : { id, state: latest })
            }
          />
          <RunSheet
            selection={selection}
            open={sheet === "run"}
            onOpenChange={closeSheet}
          />
          <StatsSheet
            open={sheet === "stats"}
            onOpenChange={closeSheet}
            window={window ?? latest.defaultWindow ?? 50}
            onWindow={setWindow}
          />
          <ChangelogSheet
            open={sheet === "changelog"}
            onOpenChange={closeSheet}
          />
        </DashboardContext>
      )}
    </main>
  )
}
