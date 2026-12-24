import { useCallback, useEffect, useState } from 'react'

export type Route = { screen: 'login' | 'register' | 'chats' } | { screen: 'chat'; id: number } | { screen: 'people'; from?: number }

function readRoute(): Route {
  const path = window.location.hash.slice(1)
  if (path === '/login') return { screen: 'login' }
  if (path === '/register') return { screen: 'register' }
  if (path === '/people') {
    const from = window.history.state?.peopleFrom
    return { screen: 'people', from: Number.isSafeInteger(from) && from > 0 ? from : undefined }
  }
  const id = Number(/^\/chats\/([1-9]\d*)$/.exec(path)?.[1])
  if (Number.isSafeInteger(id)) return { screen: 'chat', id }
  return { screen: 'chats' }
}

function routeHash(route: Route) {
  return route.screen === 'chat' ? `#/chats/${route.id}` : `#/${route.screen}`
}

export function useRoute() {
  const [route, setRoute] = useState(readRoute)
  useEffect(() => {
    const sync = () => setRoute(readRoute())
    window.addEventListener('popstate', sync)
    window.addEventListener('hashchange', sync)
    return () => {
      window.removeEventListener('popstate', sync)
      window.removeEventListener('hashchange', sync)
    }
  }, [])

  const navigate = useCallback((next: Route, replace = false) => {
    const hash = routeHash(next)
    if (window.location.hash === hash) return
    const state = next.screen === 'people' ? { peopleFrom: next.from, peopleOpenedInApp: !replace } : null
    if (replace) window.history.replaceState(state, '', hash)
    else window.history.pushState(state, '', hash)
    setRoute(next)
  }, [])

  return { route, navigate }
}
