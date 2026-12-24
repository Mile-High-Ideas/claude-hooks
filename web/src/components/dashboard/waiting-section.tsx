import { GripVerticalIcon } from "lucide-react"
import { useState, type DragEvent } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import {
  E2EAskedBadge,
  E2ESkippedBadge,
} from "@/components/dashboard/run-badges"
import { RunProblemBadge } from "@/components/dashboard/run-problem"
import { RunRow } from "@/components/dashboard/run-row"
import { Section } from "@/components/dashboard/section"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { duration } from "@/lib/format"
import { downTarget, movedTo } from "@/lib/runs"
import type { WaitingRun } from "@/lib/types"

type Edge = "before" | "after"

/** Which side of the row a drop at this pointer lands on. */
function edgeAt(event: DragEvent<HTMLElement>): Edge {
  const box = event.currentTarget.getBoundingClientRect()
  return event.clientY > box.top + box.height / 2 ? "after" : "before"
}

const EDGE_CLASS: Record<Edge, string> = {
  before: "shadow-[0_-2px_0_var(--running)]",
  after: "shadow-[0_2px_0_var(--running)]",
}

function WaitingRow({
  run,
  draggedId,
  onDragId,
  onDropAt,
}: {
  run: WaitingRun
  draggedId: string | null
  onDragId: (id: string | null) => void
  onDropAt: (edge: Edge) => void
}) {
  const { state } = useDashboard()
  const [edge, setEdge] = useState<Edge | null>(null)
  const down = downTarget(state, run)
  const mine = draggedId === run.id
  return (
    <RunRow
      run={run}
      media={
        <span className="flex items-center gap-1 text-muted-foreground">
          <GripVerticalIcon className="size-3.5" aria-hidden />
          {run.position}
        </span>
      }
      badges={
        <>
          {Boolean(run.heldAt) && <ToneBadge tone="warning">on hold</ToneBadge>}
          {down && (
            <ToneBadge tone="warning">
              {down.label} doesn&apos;t answer
            </ToneBadge>
          )}
          <RunProblemBadge run={run} />
          <E2ESkippedBadge skip={run.e2eSkip} />
          <E2EAskedBadge ask={run.e2eAsk} />
        </>
      }
      about={[run.repo, run.subject].filter(Boolean).join(" · ")}
      aside={duration(run.waitMs)}
      className={[
        mine ? "opacity-40" : "",
        edge && !mine ? EDGE_CLASS[edge] : "",
      ].join(" ")}
      draggable
      onDragStart={(event) => {
        event.dataTransfer.effectAllowed = "move"
        event.dataTransfer.setData("text/plain", run.id)
        onDragId(run.id)
      }}
      onDragEnd={() => onDragId(null)}
      onDragOver={(event) => {
        if (draggedId === null) return
        event.preventDefault()
        setEdge(edgeAt(event))
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null))
          setEdge(null)
      }}
      onDrop={(event) => {
        setEdge(null)
        if (draggedId === null) return
        event.preventDefault()
        onDropAt(edgeAt(event))
      }}
    />
  )
}

/** The line, in serving order. Dragging a row changes it. */
export function WaitingSection({
  draggedId,
  onDragId,
}: {
  draggedId: string | null
  onDragId: (id: string | null) => void
}) {
  const { state, actions } = useDashboard()
  const { waiting } = state
  const drop = (target: string, edge: Edge) => {
    if (draggedId === null) return
    onDragId(null)
    if (draggedId === target) return
    const ids = waiting.map((w) => w.id)
    void actions.reorder(movedTo(ids, draggedId, target, edge === "after"))
  }
  return (
    <Section
      title="Waiting"
      note={
        waiting.length > 1
          ? "drag to reorder, or onto a running commit to swap"
          : undefined
      }
      empty={waiting.length === 0 && "No one is waiting."}
    >
      {waiting.map((run) => (
        <WaitingRow
          key={run.id}
          run={run}
          draggedId={draggedId}
          onDragId={onDragId}
          onDropAt={(edge) => drop(run.id, edge)}
        />
      ))}
    </Section>
  )
}
