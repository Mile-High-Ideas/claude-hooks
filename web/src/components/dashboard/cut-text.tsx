import { Hint } from "@/components/dashboard/hint"
import { useIsCut } from "@/hooks/use-is-cut"
import { cn } from "@/lib/utils"

/**
 * One line of text that is cut off where it does not fit, and then shows whole
 * on hover and keyboard focus. This is the only place that cuts text
 * (cut-text.test.tsx), so none is hidden for good.
 */
export function CutText({
  text,
  hint,
  focusable = true,
  className,
}: {
  text: string
  hint?: string
  /** False inside a button, which takes the focus itself. */
  focusable?: boolean
  className?: string
}) {
  const [ref, cut] = useIsCut<HTMLSpanElement>(text)
  const whole = [cut ? text : "", hint].filter(Boolean).join("\n")
  return (
    <Hint text={whole}>
      <span
        ref={ref}
        tabIndex={cut && focusable ? 0 : undefined}
        className={cn("block w-fit max-w-full min-w-0 truncate", className)}
      >
        {text}
      </span>
    </Hint>
  )
}
