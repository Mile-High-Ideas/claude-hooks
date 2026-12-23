import { expect, it } from "vitest"

import { parseChangelog } from "@/lib/changelog"
import { clock, duration, fileSize, stripAnsi } from "@/lib/format"

it.each([
  [null, "-"],
  [Number.NaN, "-"],
  [850, "850ms"],
  [12340, "12.3s"],
  [185000, "3m05s"],
  [3720000, "1h02m"],
])("writes %s ms as %s", (ms, want) => {
  expect(duration(ms)).toBe(want)
})

it("adds the date to a time of another day", () => {
  const at = new Date(2026, 11, 22, 9, 5, 7)
  const same = clock(at.getTime(), new Date(2026, 11, 22, 20))
  expect(clock(at.getTime(), new Date(2026, 11, 23))).toMatch(
    new RegExp(`.+ ${same}$`)
  )
  expect(clock(null)).toBe("-")
})

it("writes file sizes", () => {
  expect([12, 2048, 3 << 20].map(fileSize)).toEqual([
    "12 B",
    "2.0 KB",
    "3.0 MB",
  ])
})

it("strips terminal colors and links", () => {
  expect(
    stripAnsi(
      "\u001b[31mred\u001b[0m \u001b]8;;http://x\u0007link\u001b]8;;\u0007"
    )
  ).toBe("red link")
})

it("reads changie's output", () => {
  const text = "# Changelog\n\n## v2 - today\n### Added\n* one\n* two\nplain\n"
  expect(parseChangelog(text)).toEqual([
    { kind: "version", text: "v2 - today" },
    { kind: "heading", text: "Added" },
    { kind: "list", items: ["one", "two"] },
    { kind: "text", text: "plain" },
  ])
})
