import type { Directive } from 'vue'

const watched = new WeakMap<Element, ResizeObserver>()

function update(el: HTMLElement): void {
  if (el.scrollWidth > el.clientWidth) el.tabIndex = 0
  else el.removeAttribute('tabindex')
}

/**
 * `v-scrollable`: a box that scrolls sideways can be focused, and so scrolled
 * with the arrow keys, for as long as it has something to scroll to. Not
 * always: a stop on every table that fits would only be one more Tab press.
 */
export const vScrollable: Directive<HTMLElement> = {
  mounted(el) {
    update(el)
    // Absent in jsdom, which lays nothing out to observe.
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => update(el))
    observer.observe(el)
    if (el.firstElementChild) observer.observe(el.firstElementChild)
    watched.set(el, observer)
  },
  updated: update,
  unmounted(el) {
    watched.get(el)?.disconnect()
  },
}
