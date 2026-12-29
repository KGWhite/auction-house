import { useEffect, useRef } from 'react'
import { VIEW_LABELS, type View } from '../view'

export function Nav({ view, inboxCount }: { view: View; inboxCount: number | undefined }) {
  // Stays put while the bar sticks to the top of the window.
  const top = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (top.current && top.current.getBoundingClientRect().top < 0) top.current.scrollIntoView()
  }, [view])

  return (
    <>
      <div ref={top} />
      <nav aria-label="主要頁面" className="on-dark sticky top-0 z-[5] border-y border-gold-dark bg-[#2c0f1c] shadow-md">
        <ul className="mx-auto flex max-w-6xl sm:px-4">
          {(Object.keys(VIEW_LABELS) as View[]).map((v) => (
            <li key={v} className="flex-1 sm:flex-none">
              <a
                href={`#${v}`}
                aria-current={v === view ? 'page' : undefined}
                className={`block border-b-4 px-3 pt-3 pb-2 text-center font-medium sm:px-8 ${
                  v === view ? 'border-gold text-gold' : 'border-transparent text-[#e6c99a] hover:text-gold'
                }`}
              >
                {VIEW_LABELS[v]}
                {v === 'inbox' && inboxCount !== undefined && (
                  <span className="ml-1.5 tabular-nums" data-testid="inbox-count">
                    {inboxCount}
                  </span>
                )}
              </a>
            </li>
          ))}
        </ul>
      </nav>
    </>
  )
}
