import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { pageProblem, recoverMissingPages } from './pageLoad'

const page = { template: '<div />' }
// What Chromium throws when a page's file is gone.
const gone = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module: /assets/PeersView-abc.js'))

function setup(peers: () => Promise<unknown> = gone) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: page },
      { path: '/peers', component: peers as never },
    ],
  })
  const load = vi.fn()
  recoverMissingPages(router, load)
  return { router, load }
}

beforeEach(() => {
  sessionStorage.clear()
  pageProblem.value = undefined
})
afterEach(() => vi.restoreAllMocks())

describe('recoverMissingPages', () => {
  it('loads the page again from the server when its code is gone', async () => {
    const { router, load } = setup()
    await router.push('/')
    await router.push('/peers?router=192.0.2.1').catch(() => {})
    expect(load).toHaveBeenCalledExactlyOnceWith('/peers?router=192.0.2.1')
    expect(pageProblem.value).toBeUndefined()
  })

  it('says so rather than reloading forever when it is still gone', async () => {
    await setup().router.push('/peers').catch(() => {})
    // The reload starts the app over, with only sessionStorage carried across.
    const { router, load } = setup()
    await router.push('/peers').catch(() => {})
    expect(load).not.toHaveBeenCalled()
    expect(pageProblem.value).toBe('missing')
    await router.push('/')
    expect(pageProblem.value).toBeUndefined()
  })

  it('does not reload where it could not remember having done so', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    const { router, load } = setup()
    await router.push('/peers').catch(() => {})
    expect(load).not.toHaveBeenCalled()
    expect(pageProblem.value).toBe('missing')
  })

  it('leaves any other navigation error alone', async () => {
    const { router, load } = setup(() => Promise.reject(new Error('a bug')))
    await router.push('/peers').catch(() => {})
    expect(load).not.toHaveBeenCalled()
    expect(pageProblem.value).toBeUndefined()
  })
})
