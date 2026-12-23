import { expect, it } from "vitest"

const sources = import.meta.glob<string>("./*.tsx", {
  query: "?raw",
  import: "default",
  eager: true,
})

// CutText shows what it cuts on hover and focus. Text cut anywhere else would be
// hidden for good.
it("is the only component that cuts text", () => {
  const cutting = Object.entries(sources)
    .filter(([, source]) =>
      /\btruncate\b|text-ellipsis|line-clamp/.test(source)
    )
    .map(([file]) => file)
  expect(cutting).toEqual(["./cut-text.tsx"])
})
