import { matchRoutes, type LoaderFunctionArgs, type RouteObject } from 'react-router'

// Crossing a link on the way to something else is quicker than this.
const HOVER_MS = 50

function loadCode(route: RouteObject) {
  // Opening the page tries again, and says so if it still fails.
  if (typeof route.lazy === 'function') void route.lazy().catch(() => {})
}

function preload(routes: RouteObject[], pathname: string) {
  for (const { route, params } of matchRoutes(routes, pathname) ?? []) {
    loadCode(route)
    // Ours only read params. See pageData.
    if (typeof route.loader === 'function') void route.loader({ params } as LoaderFunctionArgs)
  }
}

// Gets a page ready when someone points at, presses, or tabs to its link. Listening on the document
// covers every link in the app.
export function preloadLinks(routes: RouteObject[]) {
  let timer: ReturnType<typeof setTimeout> | undefined

  function onIntent(e: Event) {
    clearTimeout(timer)
    const link = e.target instanceof Element ? e.target.closest('a') : null
    if (!link?.href || link.origin !== window.location.origin) return
    const { pathname } = link
    if (pathname === window.location.pathname) return
    if (e.type === 'pointerover') timer = setTimeout(() => preload(routes, pathname), HOVER_MS)
    else preload(routes, pathname)
  }

  for (const type of ['pointerover', 'pointerdown', 'focusin']) {
    document.addEventListener(type, onIntent, { passive: true })
  }
}

export function preloadCodeWhenIdle(routes: RouteObject[]) {
  const loadAll = (list: RouteObject[]) => {
    for (const route of list) {
      loadCode(route)
      loadAll(route.children ?? [])
    }
  }
  // Safari doesn't have requestIdleCallback.
  if ('requestIdleCallback' in window) requestIdleCallback(() => loadAll(routes))
  else setTimeout(() => loadAll(routes), 1000)
}
