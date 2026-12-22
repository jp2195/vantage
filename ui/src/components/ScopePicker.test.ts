import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { declarationsOf } from '@/test-support/styleText'

// A <select> is as wide as its longest option, and a peer option reads
// "10.0.0.80 · AS4200000002 · 2 collectors". Laid out on one line that
// never wrapped, the Peer and Collector controls ran 199px past the right
// edge of a 390px phone and the whole page scrolled sideways, on Routes
// and on Session history. Measured in a browser; jsdom applies no
// component stylesheet, so these read the rules themselves.
describe('ScopePicker layout', () => {
  const of = (selector: string) => declarationsOf('components/ScopePicker.vue', selector)

  it('wraps its controls onto a second line rather than past the screen edge', () => {
    expect(of('.picker')).toContain('flex-wrap: wrap')
  })

  it('lets a control be narrower than its longest option', () => {
    expect(of('label')).toContain('max-width: 100%')
    expect(of('select')).toContain('max-width: 100%')
  })
})

type Answer = { data?: unknown; error?: Error; isPending?: boolean }
let routers: Answer
let peers: Answer
const asQuery = (a: Answer) => ({ data: ref(a.data), error: ref(a.error), isPending: ref(a.isPending ?? false) })
vi.mock('@/api/queries', () => ({ useRouters: () => asQuery(routers), usePeers: () => asQuery(peers) }))
const ScopePicker = (await import('./ScopePicker.vue')).default

// A list with nothing in it looks the same whether there is nothing to
// choose, the request is on its way, or it failed.
describe('ScopePicker without its lists', () => {
  const pick = (router?: string) => mount(ScopePicker, { props: { pinsCollector: true, router } })
  beforeEach(() => {
    routers = { data: { data: [{ ip: '192.0.2.1', sysname: 'xr-pe1' }, { ip: '192.0.2.2', sysname: '' }] } }
    peers = { data: { data: [] } }
  })

  it('says the routers could not be loaded', () => {
    routers = { error: new Error('timed out') }
    expect(pick().get('[data-picker-error][role="alert"]').text()).toContain('timed out')
  })

  it("says the chosen router's peers could not be loaded", () => {
    peers = { error: new Error('timed out') }
    expect(pick('192.0.2.1').get('[data-picker-error]').text()).toContain("this router's peers")
  })

  it('says a list is loading while it is, and nothing once it is there', () => {
    routers = { isPending: true }
    peers = { isPending: true }
    expect(pick('192.0.2.1').findAll('select').map((s) => s.findAll('option')[0].text())).toEqual([
      'Loading routers…',
      'Loading peers…',
    ])
    routers = { data: { data: [] } }
    peers = { data: { data: [] } }
    const w = pick()
    expect(w.text()).not.toContain('Loading')
    expect(w.find('[data-picker-error]').exists()).toBe(false)
  })

  it('names a router that sent no name by its address alone', () => {
    const names = pick().findAll('select')[0].findAll('option').slice(1).map((o) => o.text())
    expect(names).toEqual(['xr-pe1 (192.0.2.1)', '192.0.2.2'])
  })
})
