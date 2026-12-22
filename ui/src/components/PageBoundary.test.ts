import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { pageProblem, stopsDrawing } from '@/lib/pageLoad'
import PageBoundary from './PageBoundary.vue'

const answer = ref<{ rows: string[] } | undefined>()
const Page = defineComponent({
  setup: () => () => h('p', answer.value ? answer.value.rows.join() : 'loading…'),
})
const Clicky = defineComponent({
  setup: () => () => h('button', { onClick: () => { throw new Error('a handler') } }, 'press'),
})

describe('PageBoundary', () => {
  beforeEach(() => {
    pageProblem.value = undefined
    answer.value = undefined
    // Vue reports what the boundary lets through, which is every error.
    vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.spyOn(console, 'warn').mockImplementation(() => {})
  })
  afterEach(() => vi.restoreAllMocks())

  it('says a page stopped working, rather than leaving it on "loading…"', async () => {
    const w = mount(PageBoundary, {
      slots: { default: () => h(Page) },
      global: { config: { errorHandler: () => {} } },
    })
    expect(w.text()).toBe('loading…')
    answer.value = {} as never
    await nextTick()
    await nextTick()
    expect(w.get('[role="alert"] h1').text()).toBe('This page stopped working')
  })

  it('keeps a page whose button failed, which is still there to read', async () => {
    const w = mount(PageBoundary, {
      slots: { default: () => h(Clicky) },
      global: { config: { errorHandler: () => {} } },
    })
    await w.get('button').trigger('click')
    expect(w.text()).toBe('press')
  })

  it('says a page did not load', async () => {
    pageProblem.value = 'missing'
    expect(mount(PageBoundary).get('h1').text()).toBe('This page did not load')
  })

  // A production build reports a numbered link in place of the phrase.
  it('knows both ways Vue names the place an error came from', () => {
    const link = (n: number | string) => `https://vuejs.org/error-reference/#runtime-${n}`
    expect(['render function', 'setup function', link(0), link(1), link(15)].map(stopsDrawing)).toEqual(Array(5).fill(true))
    expect(['native event handler', link(5), link(10), 'https://vuejs.org/error-reference/#runtime-m'].map(stopsDrawing)).toEqual(Array(4).fill(false))
  })
})
