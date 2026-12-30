import { useSyncExternalStore } from 'react'

/** The part of the game that is shown, kept in the URL so that the back button and reloading work. */
export type View = 'auctions' | 'slaves' | 'dungeon' | 'inbox'

export const VIEW_LABELS: Record<View, string> = { auctions: '拍賣場', slaves: '奴隸', dungeon: '地下城', inbox: '包裹' }

/** The pages outside the game, each with a path of its own. */
export type AuthMode = 'login' | 'register'

export function viewFromHash(hash: string): View {
  const name = hash.replace(/^#/, '')
  return Object.hasOwn(VIEW_LABELS, name) ? (name as View) : 'auctions'
}

export function authModeFromPath(path: string): AuthMode | null {
  const name = path.replace(/^\/|\/$/g, '')
  return name === 'login' || name === 'register' ? name : null
}

/**
 * Where the browser belongs instead of the given address, or null when it is
 * right. The hash survives the login page, so that logging in leads to the view
 * that was asked for.
 */
export function redirectFor(loggedIn: boolean, path: string, hash: string): string | null {
  const onAuthPage = authModeFromPath(path) !== null
  if (loggedIn === !onAuthPage) return null
  return (loggedIn ? '/' : '/login') + hash
}

export function showView(view: View) {
  window.location.hash = view
}

/** Changes the address without loading a page. */
export function navigate(url: string, how: 'push' | 'replace') {
  if (how === 'push') window.history.pushState(null, '', url)
  else window.history.replaceState(null, '', url)
  window.dispatchEvent(new PopStateEvent('popstate')) // the browser tells only of its own navigations
}

function subscribe(onChange: () => void) {
  window.addEventListener('hashchange', onChange)
  window.addEventListener('popstate', onChange)
  return () => {
    window.removeEventListener('hashchange', onChange)
    window.removeEventListener('popstate', onChange)
  }
}

export function useView(): View {
  return useSyncExternalStore(subscribe, () => viewFromHash(window.location.hash))
}

export function usePath(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname)
}
