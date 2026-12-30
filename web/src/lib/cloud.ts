import { currentSteps } from "@/lib/runs"
import type { CloudRun, StepResult } from "@/lib/types"

/** What marks a cloud run's row. */
export function cloudResult({ run, lost }: CloudRun): StepResult | "pending" {
  if (run.state === "finished") return run.exitCode === 0 ? "passed" : "failed"
  if (lost) return "warning"
  if (run.state === "waiting") return "pending"
  return run.steps.some((s) => s.result === "failed") ? "failed" : "running"
}

/** What a cloud run is doing, or how it went, in one line. */
export function cloudAbout({ run }: CloudRun): string {
  if (run.state === "running") return currentSteps(run)
  if (run.state === "waiting") return "Waiting for a slot in its session"
  if (run.failure) return `Failed: ${run.failure}`
  return [run.repo, run.subject].filter(Boolean).join(" · ")
}

export function cloudLogURL(id: string): string {
  return `/api/cloud/log?id=${encodeURIComponent(id)}`
}
