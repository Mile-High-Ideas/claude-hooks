import { cva, type VariantProps } from "class-variance-authority"
import type { ReactNode } from "react"

import { Hint } from "@/components/dashboard/hint"
import { Badge } from "@/components/ui/badge"

const toneVariants = cva("", {
  variants: {
    tone: {
      plain: "bg-muted text-muted-foreground",
      success: "bg-success/12 text-success",
      warning: "bg-warning/15 text-warning",
      failure: "bg-destructive/10 text-destructive",
      remote: "bg-remote/12 text-remote",
      local: "bg-local/12 text-local",
      mixed: "bg-linear-to-r from-local/20 to-remote/20 text-foreground",
      assumed: "border-local/30 text-local",
    },
    small: { true: "h-4 px-1.5 text-[0.65rem]", false: "" },
  },
  defaultVariants: { tone: "plain", small: false },
})

export type Tone = NonNullable<VariantProps<typeof toneVariants>["tone"]>

export function ToneBadge({
  tone,
  small,
  hint,
  children,
}: VariantProps<typeof toneVariants> & { hint?: string; children: ReactNode }) {
  return (
    <Hint text={hint}>
      <Badge
        variant="outline"
        tabIndex={hint ? 0 : undefined}
        className={toneVariants({ tone, small })}
      >
        {children}
      </Badge>
    </Hint>
  )
}
