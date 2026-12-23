import type { ReactElement } from "react"

import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"

/** Shows text on hover and focus of its one child, or nothing without text. */
export function Hint({
  text,
  children,
}: {
  text?: string
  children: ReactElement
}) {
  if (!text) return children
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent className="max-w-lg wrap-anywhere whitespace-pre-line">
        {text}
      </TooltipContent>
    </Tooltip>
  )
}
