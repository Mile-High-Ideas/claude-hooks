import { createContext, useContext } from "react"

import type { Problem, QueueActions } from "@/hooks/use-queue-actions"
import type { Selection } from "@/lib/selection"
import type { QueueState, RunRef } from "@/lib/types"

export interface DashboardValue {
  state: QueueState
  actions: QueueActions
  /** Runs being stopped, requeued or let through, by runKey. */
  busy: ReadonlySet<string>
  /** What last went wrong with a run's actions, by runKey. */
  problems: ReadonlyMap<string, Problem>
  /** Puts a run's problem away. */
  dismissProblem: (run: RunRef) => void
  /** Opens a run's sheet. */
  openRun: (run: Selection) => void
}

export const DashboardContext = createContext<DashboardValue | null>(null)

export function useDashboard(): DashboardValue {
  const value = useContext(DashboardContext)
  if (!value) throw new Error("useDashboard needs a DashboardContext")
  return value
}
