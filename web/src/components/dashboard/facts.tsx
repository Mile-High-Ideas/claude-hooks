import type { ReactNode } from "react"

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
} from "@/components/ui/table"

/** Names and values, without the ones that have none. */
export function Facts({ facts }: { facts: [string, ReactNode][] }) {
  return (
    <Table>
      <TableBody>
        {facts
          .filter(([, value]) => value)
          .map(([name, value]) => (
            <TableRow key={name}>
              <TableHead scope="row" className="h-8 w-28 text-muted-foreground">
                {name}
              </TableHead>
              <TableCell className="py-1.5 wrap-anywhere whitespace-normal">
                {value}
              </TableCell>
            </TableRow>
          ))}
      </TableBody>
    </Table>
  )
}
