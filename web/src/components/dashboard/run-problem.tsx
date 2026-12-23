import { useDashboard } from "@/components/dashboard/dashboard-context"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { runKey } from "@/lib/runs"
import type { RunRef } from "@/lib/types"

/** The last action on a run that failed, until it is put away or tried again. */
export function RunProblem({ run }: { run: RunRef }) {
  const { problems, dismissProblem } = useDashboard()
  const problem = problems.get(runKey(run))
  if (!problem) return null
  return (
    <Alert variant="destructive">
      <AlertTitle>{problem.what}</AlertTitle>
      <AlertDescription>{problem.why}</AlertDescription>
      <AlertAction>
        <Button variant="ghost" size="xs" onClick={() => dismissProblem(run)}>
          Dismiss
        </Button>
      </AlertAction>
    </Alert>
  )
}

/** Marks a run in the list whose last action failed. */
export function RunProblemBadge({ run }: { run: RunRef }) {
  const { problems } = useDashboard()
  const problem = problems.get(runKey(run))
  if (!problem) return null
  return (
    <ToneBadge tone="failure" hint={`${problem.what}: ${problem.why}`}>
      action failed
    </ToneBadge>
  )
}
