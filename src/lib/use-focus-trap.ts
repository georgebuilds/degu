import type { RefObject } from 'preact'
import { useLayoutEffect } from 'preact/hooks'

const FOCUSABLE =
  'a[href],button,input:not([type="hidden"]),select,textarea,[tabindex]'

function visibleTabStops(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(element => {
    if (element.tabIndex < 0 || element.matches(':disabled') || element.closest('[hidden],[inert]')) {
      return false
    }
    const { visibility } = getComputedStyle(element)
    if (visibility === 'hidden' || visibility === 'collapse') return false
    for (let current: HTMLElement | null = element; current; current = current.parentElement) {
      if (getComputedStyle(current).display === 'none') return false
      if (current === container) break
    }
    return true
  })
}

export function useFocusTrap(
  containerRef: RefObject<HTMLElement | null>,
  active: boolean
): void {
  useLayoutEffect(() => {
    if (!active) return
    const container = containerRef.current
    if (!container) return
    const previouslyFocused = document.activeElement as HTMLElement | null
    const [initial] = visibleTabStops(container)
    initial?.focus()

    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Tab') return
      const focusable = visibleTabStops(container)
      if (focusable.length === 0) return
      const first = focusable[0]!
      const last = focusable[focusable.length - 1]!
      const activeEl = document.activeElement as HTMLElement | null
      if (e.shiftKey) {
        if (activeEl === first || !container.contains(activeEl)) {
          e.preventDefault()
          last.focus()
        }
      } else {
        if (activeEl === last) {
          e.preventDefault()
          first.focus()
        }
      }
    }

    container.addEventListener('keydown', onKey)
    return () => {
      container.removeEventListener('keydown', onKey)
      if (previouslyFocused && document.contains(previouslyFocused)) {
        try { previouslyFocused.focus() } catch { /* ignore */ }
      }
    }
  }, [active, containerRef])
}
