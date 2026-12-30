import { useEffect, useState, useSyncExternalStore } from 'react'

/** Chromium only; not in TypeScript's DOM types. */
interface InstallPromptEvent extends Event {
  prompt: () => Promise<unknown>
}

let installPrompt: InstallPromptEvent | null = null
const installListeners = new Set<() => void>()

function setInstallPrompt(e: InstallPromptEvent | null) {
  installPrompt = e
  installListeners.forEach((f) => f())
}

/** Call once, before rendering: the browser may offer the installation very early. */
export function startPwa() {
  addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    setInstallPrompt(e as InstallPromptEvent)
  })
  addEventListener('appinstalled', () => setInstallPrompt(null))
  // Not in development, where it would outlive the dev server on that port.
  if (import.meta.env.PROD && 'serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' }).catch(() => {
      // The game works without it; only the offline page is missing.
    })
  }
}

/** Opens the browser's install dialog; null when it offers none (already installed, or unsupported). */
export function useInstall(): (() => void) | null {
  const e = useSyncExternalStore(
    (f) => {
      installListeners.add(f)
      return () => installListeners.delete(f)
    },
    () => installPrompt,
  )
  if (!e) return null
  return () => {
    setInstallPrompt(null) // each event can be used only once
    void e.prompt()
  }
}

export function useOnline(): boolean {
  return useSyncExternalStore(
    (f) => {
      addEventListener('online', f)
      addEventListener('offline', f)
      return () => {
        removeEventListener('online', f)
        removeEventListener('offline', f)
      }
    },
    () => navigator.onLine,
  )
}

/** The hashed files that a build's index.html loads; they change with every change to the app. */
export function builtFiles(html: string): string[] {
  return [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]).sort()
}

/** Whether html is the page of another build. A page without any build, such as a Wi-Fi login page, is not. */
export function isOtherBuild(running: string[], html: string): boolean {
  const files = builtFiles(html)
  return running.length > 0 && files.length > 0 && files.join() !== running.join()
}

// Read at startup, before anything else adds elements to the page.
const running = typeof document === 'undefined' ? [] : builtFiles(document.head.innerHTML)

/**
 * An installed app is resumed rather than loaded again, so it could run an old
 * version for days. Checks whenever the event stream (re)opens: that happens on
 * every return to the app, and after an update, which restarts the web server.
 */
export function useNewVersion(live: boolean): { available: boolean; dismiss: () => void } {
  const [available, setAvailable] = useState(false)
  useEffect(() => {
    if (!live) return
    let cancelled = false
    fetch('/', { cache: 'no-cache' })
      .then(async (res) => {
        const other = res.ok && isOtherBuild(running, await res.text())
        if (!cancelled && other) setAvailable(true)
      })
      .catch(() => {}) // checked again on the next reconnection
    return () => {
      cancelled = true
    }
  }, [live])
  return { available, dismiss: () => setAvailable(false) }
}
