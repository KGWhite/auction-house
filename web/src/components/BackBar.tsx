import { VIEW_LABELS, useOpenedFrom } from '../view'

/** The way back to the view that opened this one. Stays in sight below the navigation. */
export function BackBar() {
  const from = useOpenedFrom()
  if (from === null) return null
  return (
    <div className="sticky top-14 z-[4]">
      <button type="button" className="btn w-full px-6 pt-2 pb-2.5 shadow-md sm:w-auto" onClick={() => window.history.back()}>
        <span aria-hidden="true">← </span>返回{VIEW_LABELS[from]}
      </button>
    </div>
  )
}
