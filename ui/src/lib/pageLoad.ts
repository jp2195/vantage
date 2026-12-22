import { ref } from 'vue'
import { isNavigationFailure, NavigationFailureType, type Router } from 'vue-router'

/**
 * What went wrong with the page on screen, for PageBoundary to say in its place.
 *
 *   missing  its code could not be fetched, even after a reload
 *   broken   it threw while drawing
 */
export const pageProblem = ref<'missing' | 'broken'>()

const RELOADED_KEY = 'vantage.reloaded-for'

/**
 * Each screen's code is a separate file, named by its content. An upgrade
 * replaces those files, so a tab opened before it asks for ones that are gone,
 * and vue-router then abandons the navigation: the link does nothing at all.
 *
 * Loading the page from the server again picks up the new files. Once, for one
 * address: if the code is still missing after that, the daemon is not serving
 * it, and a reload loop would hide the fact.
 */
export function recoverMissingPages(
  router: Router,
  load: (path: string) => void = (path) => window.location.assign(path),
): void {
  router.onError((err, to) => {
    if (!isMissingCode(err)) return
    if (alreadyReloaded(to.fullPath)) pageProblem.value = 'missing'
    else load(to.fullPath)
  })
  router.afterEach((_to, _from, failure) => {
    // Asking for the page already behind the message is asking to see it.
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) return
    pageProblem.value = undefined
    forgetReload()
  })
}

/**
 * Whether an error Vue reports took the page down with it: thrown by a setup
 * or a render, rather than by a click handler on a page still on screen.
 * `info` is a phrase in development and a numbered link in production.
 */
export function stopsDrawing(info: string): boolean {
  return /^(setup function|render function|component update)$|#runtime-(0|1|15)$/.test(info)
}

/** Each engine words a failed import() differently, and none gives it a type. */
function isMissingCode(err: unknown): boolean {
  return (
    err instanceof Error &&
    /dynamically imported module|importing a module script failed|unable to preload css/i.test(err.message)
  )
}

/**
 * Whether this address was already reloaded for. Where storage is blocked the
 * answer is yes: a reload could not be told from a first try and might repeat
 * forever, so the page is reported missing instead.
 */
function alreadyReloaded(path: string): boolean {
  try {
    if (sessionStorage.getItem(RELOADED_KEY) === path) return true
    sessionStorage.setItem(RELOADED_KEY, path)
    return false
  } catch {
    return true
  }
}

function forgetReload(): void {
  try {
    sessionStorage.removeItem(RELOADED_KEY)
  } catch {
    /* nothing was stored */
  }
}
