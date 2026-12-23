import { useEffect, useState } from "react"

import { Hint } from "@/components/dashboard/hint"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

const ARMED_MS = 4000

interface ActionProps {
  label: string
  hint: string
  /** The accessible name, which says which run it is about. */
  name: string
  onAct: () => Promise<void>
}

/** Off while its action is on its way. */
export function ActionButton({
  label,
  hint,
  name,
  warning = false,
  onAct,
}: ActionProps & { warning?: boolean }) {
  const [sending, setSending] = useState(false)
  const act = async () => {
    setSending(true)
    await onAct()
    setSending(false)
  }
  return (
    <Hint text={hint}>
      <Button
        variant="outline"
        size="sm"
        aria-label={name}
        disabled={sending}
        onClick={act}
        className={cn(warning && "text-warning")}
      >
        {label}
      </Button>
    </Hint>
  )
}

/** Asks twice: the first click arms it for a few seconds, the second acts. */
export function ConfirmButton({
  label,
  confirmLabel = "Confirm",
  hint,
  name,
  disabled,
  danger = false,
  onAct,
}: ActionProps & {
  confirmLabel?: string
  disabled: boolean
  danger?: boolean
}) {
  const [armed, setArmed] = useState(false)

  useEffect(() => {
    if (!armed) return
    const timer = setTimeout(() => setArmed(false), ARMED_MS)
    return () => clearTimeout(timer)
  }, [armed])

  const click = () => {
    setArmed(!armed)
    if (armed) void onAct()
  }
  return (
    <Hint text={hint}>
      <Button
        variant={armed ? "default" : danger ? "destructive" : "outline"}
        size="sm"
        aria-label={armed ? `Confirm: ${name}` : name}
        disabled={disabled}
        onClick={click}
      >
        {armed ? confirmLabel : label}
      </Button>
    </Hint>
  )
}

/**
 * A button that is there but cannot work for this run, and why. The reason is
 * on a span, because a disabled button takes neither pointer nor focus.
 */
export function UnavailableButton({
  label,
  reason,
}: {
  label: string
  reason: string
}) {
  return (
    <Hint text={reason}>
      <span
        role="note"
        tabIndex={0}
        aria-label={`${label}: not available. ${reason}`}
        className="inline-flex cursor-not-allowed rounded-md"
      >
        <Button variant="outline" size="sm" disabled aria-hidden>
          {label}
        </Button>
      </span>
    </Hint>
  )
}
