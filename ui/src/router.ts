import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalizedLoaded,
  type RouteLocationRaw,
  type RouteRecordRaw,
} from 'vue-router'
import { recoverMissingPages } from '@/lib/pageLoad'
import { peerLabel } from '@/lib/peerId'
// Not lazy, unlike the screens: it is what shows when something is missing.
import NotFoundView from '@/views/NotFoundView.vue'

declare module 'vue-router' {
  interface RouteMeta {
    /** What the page is called, for the browser tab and its history. */
    title?: string | ((route: RouteLocationNormalizedLoaded) => string)
    /**
     * The breadcrumb trail AppShell draws above a screen that has a parent,
     * ending in the screen itself (no `to`). Top-level screens leave it out.
     */
    crumbs?: (route: RouteLocationNormalizedLoaded) => { label: string; to?: RouteLocationRaw }[]
  }
}

const param = (v: string | string[]) => (Array.isArray(v) ? v[0] : v)

/** A Looking glass search, as its URL carries one. */
const lookingGlass = (mode: string, q: string) => ({ path: '/looking-glass', query: { mode, q } })

const routes: RouteRecordRaw[] = [
  // AppShell has no nav entry for "/" itself, so a bare visit lands
  // somewhere the nav actually highlights rather than a blank main. Monitor,
  // because it answers the first question anyone opening this has: is
  // collection healthy, and is anything down?
  { path: '/', redirect: '/monitor' },
  {
    path: '/routers',
    name: 'routers',
    component: () => import('@/views/RoutersView.vue'),
    meta: { title: 'Routers' },
  },
  { path: '/peers', name: 'peers', component: () => import('@/views/PeersView.vue'), meta: { title: 'Peers' } },
  {
    path: '/peers/:router/:peer',
    name: 'peer-detail',
    component: () => import('@/views/PeerDetailView.vue'),
    meta: {
      title: (r) => `${peerLabel(param(r.params.peer))} · Peers`,
      // Back to every peer, then to this router's peers (PeersView reads
      // ?router=), then this one.
      crumbs: (r) => [
        { label: 'Peers', to: '/peers' },
        { label: param(r.params.router), to: { path: '/peers', query: { router: param(r.params.router) } } },
        { label: param(r.params.peer) },
      ],
    },
  },
  {
    path: '/looking-glass',
    name: 'looking-glass',
    component: () => import('@/views/LookingGlassView.vue'),
    meta: { title: 'Looking glass' },
  },
  { path: '/routes', name: 'routes', component: () => import('@/views/RoutesView.vue'), meta: { title: 'Routes' } },
  {
    path: '/topology',
    name: 'topology',
    component: () => import('@/views/TopologyView.vue'),
    meta: { title: 'AS paths' },
  },
  {
    path: '/link-state',
    name: 'link-state',
    component: () => import('@/views/LinkStateView.vue'),
    meta: { title: 'Link state' },
  },
  { path: '/events', name: 'events', component: () => import('@/views/EventsView.vue'), meta: { title: 'Events' } },
  {
    path: '/session-history',
    name: 'session-history',
    component: () => import('@/views/SessionHistoryView.vue'),
    meta: { title: 'Session history' },
  },
  // The paths other programs link to, documented under GET /v1/module. They
  // name a thing rather than a screen, so which screen answers can change
  // without breaking a link drawn elsewhere. The prefix takes the rest of
  // the path because it has a slash of its own.
  { path: '/routing/as/:asn', redirect: (to) => lookingGlass('asn', param(to.params.asn)) },
  {
    path: '/routing/prefix/:prefix(.+)',
    redirect: (to) => lookingGlass('prefix', param(to.params.prefix)),
  },
  { path: '/monitor', name: 'monitor', component: () => import('@/views/MonitorView.vue'), meta: { title: 'Monitor' } },
  {
    path: '/collectors',
    name: 'collectors',
    component: () => import('@/views/CollectorsView.vue'),
    meta: { title: 'Collectors' },
  },
  // A design reference for whoever works on the tables, not a screen for an
  // operator, so only a development build has it.
  ...(import.meta.env.DEV
    ? [{ path: '/states', name: 'states', component: () => import('@/views/StatesView.vue'), meta: { title: 'Table states' } }]
    : []),
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFoundView, meta: { title: 'Nothing here' } },
]

export const router = createRouter({
  // webui.Handler() falls back to index.html for any path that is not a
  // real file (see webui/webui.go), which is what makes createWebHistory
  // -- real paths, no #-fragment -- work for a deep link like /peers.
  history: createWebHistory(),
  routes,
})

recoverMissingPages(router)

// Eleven screens under one title made browser tabs and history useless.
router.afterEach((to) => {
  const title = typeof to.meta.title === 'function' ? to.meta.title(to) : to.meta.title
  document.title = title ? `${title} · Vantage` : 'Vantage'
})
