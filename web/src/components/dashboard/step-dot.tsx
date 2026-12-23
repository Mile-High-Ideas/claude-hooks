import { cva } from "class-variance-authority"

import type { StepResult } from "@/lib/types"

const dotVariants = cva("inline-block size-2.5 shrink-0 rounded-full", {
  variants: {
    result: {
      passed: "bg-success",
      failed: "bg-destructive",
      warning: "bg-warning",
      ended: "bg-muted-foreground/60",
      skipped: "border-[1.5px] border-muted-foreground/60",
      pending: "border-[1.5px] border-dashed border-muted-foreground/60",
      running: "animate-pulse bg-running motion-reduce:animate-none",
    },
  },
})

export function StepDot({
  result,
  label,
}: {
  result: StepResult | "pending"
  label?: string
}) {
  return (
    <i
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={dotVariants({ result })}
    />
  )
}
