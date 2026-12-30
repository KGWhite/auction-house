import { useEffect, useId, useRef, type ReactNode } from 'react'

interface Props {
  title: string
  subtitle: ReactNode
  onClose: () => void
  children: ReactNode
}

/** A modal with a heading that stays in place while its list scrolls. Closes on ×, Esc and a tap outside. */
export function Dialog({ title, subtitle, onClose, children }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  useEffect(() => {
    const d = dialog.current
    d?.showModal()
    return () => d?.close()
  }, [])

  return (
    <dialog
      ref={dialog}
      aria-labelledby={titleId}
      className="slab m-auto w-[calc(100%-1.5rem)] max-w-lg p-0 text-ink backdrop:bg-[#1c0a10]/65"
      onCancel={(e) => {
        e.preventDefault() // unmounting closes it
        onClose()
      }}
      onClick={(e) => e.target === dialog.current && onClose()}
    >
      <div className="flex max-h-[80dvh] flex-col">
        <div className="flex items-start justify-between gap-4 border-b border-[#dccdaf] px-4 py-3">
          <div>
            <h2 id={titleId} className="text-xl font-bold">
              {title}
            </h2>
            <div className="text-sm text-ink-soft">{subtitle}</div>
          </div>
          <button type="button" aria-label="關閉" className="-m-1 cursor-pointer p-2 text-2xl leading-none" onClick={onClose}>
            ×
          </button>
        </div>
        {children}
      </div>
    </dialog>
  )
}
