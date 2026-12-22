import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { h, withDirectives } from 'vue'
import { vScrollable } from './scrollable'

// jsdom lays nothing out, so the widths are given.
const box = (scrollWidth: number) => ({
  props: { n: Number },
  render: () => withDirectives(h('div'), [[{
    ...vScrollable,
    beforeMount(el: HTMLElement) {
      Object.defineProperty(el, 'scrollWidth', { value: scrollWidth })
      Object.defineProperty(el, 'clientWidth', { value: 300 })
    },
  }]]),
})

describe('v-scrollable', () => {
  it('lets the keyboard reach a box that scrolls', () => {
    expect(mount(box(900)).attributes('tabindex')).toBe('0')
  })
  it('adds no stop for one that fits', () => {
    expect(mount(box(300)).attributes('tabindex')).toBeUndefined()
  })
})
