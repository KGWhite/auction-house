import { useSyncExternalStore } from 'react'

/** The part of the page that is shown, kept in the URL so that the back button and reloading work. */
export type View = 'auctions' | 'slaves' | 'dungeon' | 'inbox'

export const VIEW_LABELS: Record<View, string> = { auctions: '拍賣場', slaves: '奴隸', dungeon: '地下城', inbox: '包裹' }

export function viewFromHash(hash: string): View {
  const name = hash.replace(/^#/, '')
  return Object.hasOwn(VIEW_LABELS, name) ? (name as View) : 'auctions'
}

export function showView(view: View) {
  window.location.hash = view
}

function subscribe(onChange: () => void) {
  window.addEventListener('hashchange', onChange)
  return () => window.removeEventListener('hashchange', onChange)
}

/** The current view; without a player there is only the auction list. */
export function useView(loggedIn: boolean): View {
  const view = useSyncExternalStore(subscribe, () => viewFromHash(window.location.hash))
  return loggedIn ? view : 'auctions'
}
