import { useLayoutEffect, useRef, useState } from "react"

/** Whether the element's text is cut off where it does not fit. */
export function useIsCut<T extends HTMLElement>(text: string) {
  const ref = useRef<T>(null)
  const [cut, setCut] = useState(false)

  useLayoutEffect(() => {
    const element = ref.current
    if (!element) return
    const observer = new ResizeObserver(() =>
      setCut(element.scrollWidth > element.clientWidth)
    )
    observer.observe(element)
    return () => observer.disconnect()
    // oxlint-disable-next-line react/exhaustive-effect-dependencies -- other text in the same box does not resize it
  }, [text])

  return [ref, cut] as const
}
