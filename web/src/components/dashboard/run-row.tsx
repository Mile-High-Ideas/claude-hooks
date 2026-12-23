import type { ComponentProps, ReactNode } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { CutText } from "@/components/dashboard/cut-text"
import { Button } from "@/components/ui/button"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemFooter,
  ItemMedia,
} from "@/components/ui/item"
import type { Selection } from "@/lib/selection"
import { cn } from "@/lib/utils"

/**
 * One run on the home page: a mark, its name, one line about it, and a time.
 * A click anywhere opens the run's sheet; the name is a button, for the
 * keyboard.
 */
export function RunRow({
  run,
  media,
  badges,
  about,
  aside,
  footer,
  className,
  ...props
}: Omit<ComponentProps<typeof Item>, "children"> & {
  run: Selection
  media: ReactNode
  badges?: ReactNode
  about: string
  aside: ReactNode
  footer?: ReactNode
}) {
  const { openRun } = useDashboard()
  return (
    <Item
      variant="outline"
      size="sm"
      role="listitem"
      onClick={() => openRun(run)}
      className={cn(
        "cursor-pointer flex-nowrap hover:bg-muted/50",
        footer && "flex-wrap",
        className
      )}
      {...props}
    >
      <ItemMedia>{media}</ItemMedia>
      <ItemContent className="min-w-0">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Button variant="link" className="h-auto p-0 text-foreground">
            {run.name}
          </Button>
          <span className="flex flex-wrap gap-1.5 empty:hidden">{badges}</span>
        </div>
        {about && <CutText text={about} className="text-muted-foreground" />}
      </ItemContent>
      <ItemActions className="font-mono text-xs text-muted-foreground tabular-nums">
        {aside}
      </ItemActions>
      {footer && <ItemFooter>{footer}</ItemFooter>}
    </Item>
  )
}
