import { useEffect } from 'react'
import type { Notice } from '../notices'

const SHOW_MS = 10_000

const STYLES: Record<Notice['kind'], string> = {
  outbid: 'bg-amber-50 text-amber-900 ring-amber-400',
  won: 'bg-emerald-50 text-emerald-900 ring-emerald-500',
}

interface Props {
  notices: Notice[]
  onDismiss: (notice: Notice) => void
}

export function Notices({ notices, onDismiss }: Props) {
  return (
    // Always rendered: screen readers only announce additions to a region they already know.
    <div
      aria-live="polite"
      className="pointer-events-none fixed inset-x-0 bottom-0 z-10 flex flex-col gap-2 p-4 sm:left-auto sm:w-96"
      data-testid="notices"
    >
      {notices.map((n) => (
        <NoticeCard key={n.id} notice={n} onDismiss={onDismiss} />
      ))}
    </div>
  )
}

function NoticeCard({ notice, onDismiss }: { notice: Notice; onDismiss: (notice: Notice) => void }) {
  useEffect(() => {
    const id = setTimeout(() => onDismiss(notice), SHOW_MS)
    return () => clearTimeout(id)
  }, [notice, onDismiss])

  return (
    <div className={`pointer-events-auto flex items-start gap-3 rounded-lg px-4 py-3 text-sm shadow-lg ring-2 ${STYLES[notice.kind]}`}>
      <div className="min-w-0 flex-1">
        <div className="text-base font-semibold break-words">{notice.title}</div>
        <div className="mt-0.5 break-words">{notice.text}</div>
        {notice.kind === 'won' && (
          <a href="#inbox" className="mt-1 inline-block font-medium underline" onClick={() => onDismiss(notice)}>
            查看包裹
          </a>
        )}
      </div>
      <button type="button" aria-label="關閉通知" className="-m-2 p-2 text-lg leading-none opacity-60 hover:opacity-100" onClick={() => onDismiss(notice)}>
        ×
      </button>
    </div>
  )
}
