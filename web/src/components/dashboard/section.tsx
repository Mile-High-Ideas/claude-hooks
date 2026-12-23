import type { ReactNode } from "react"

import { Empty, EmptyDescription } from "@/components/ui/empty"
import { ItemGroup } from "@/components/ui/item"

export function Section({
  title,
  note,
  empty,
  children,
}: {
  title: string
  note?: string
  /** What to say instead of the children when there are none. */
  empty?: string | false
  children?: ReactNode
}) {
  return (
    <section aria-label={title} className="flex flex-col gap-2">
      <div className="flex items-baseline gap-2">
        <h2 className="text-sm font-medium">{title}</h2>
        <span className="text-xs text-muted-foreground">{note}</span>
      </div>
      {empty ? (
        <Empty className="border p-4">
          <EmptyDescription>{empty}</EmptyDescription>
        </Empty>
      ) : (
        <ItemGroup className="has-data-[size=sm]:gap-1.5">{children}</ItemGroup>
      )}
    </section>
  )
}
