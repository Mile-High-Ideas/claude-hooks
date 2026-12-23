import type { ReactNode } from "react"

import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet"
import { cn } from "@/lib/utils"

/** The sheet all details open in. */
export function SidePanel({
  open,
  onOpenChange,
  title,
  description,
  narrow = false,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description: ReactNode
  narrow?: boolean
  children: ReactNode
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        // The panel takes the focus, not its first control: that would show
        // the tooltip of whatever comes first.
        tabIndex={-1}
        onOpenAutoFocus={(event) => {
          event.preventDefault()
          if (event.currentTarget instanceof HTMLElement)
            event.currentTarget.focus()
        }}
        className={cn(
          "data-[side=right]:w-full",
          narrow
            ? "data-[side=right]:sm:max-w-xl"
            : "data-[side=right]:sm:max-w-4xl"
        )}
      >
        <SheetHeader className="pr-12">
          <SheetTitle className="flex flex-wrap items-center gap-2">
            {title}
          </SheetTitle>
          <SheetDescription className="wrap-anywhere">
            {description}
          </SheetDescription>
        </SheetHeader>
        {children}
      </SheetContent>
    </Sheet>
  )
}
