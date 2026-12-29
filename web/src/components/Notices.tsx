import { useEffect } from 'react'
import laurel from '../assets/laurel.svg'
import swords from '../assets/swords.svg'
import type { Notice } from '../notices'

const SHOW_MS = 10_000

const STYLES: Record<Notice['kind'], string> = {
  outbid: 'bg-[#fff1d6] text-[#5a2405] ring-ember',
  won: 'bg-laurel text-[#fdf6e3] ring-gold',
}

const ICONS: Record<Notice['kind'], string> = { outbid: swords, won: laurel }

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
    <div className={`pointer-events-auto flex items-start gap-3 rounded-sm px-4 py-3 text-sm shadow-xl ring-2 ${STYLES[notice.kind]}`}>
      <img src={ICONS[notice.kind]} alt="" className="size-12 shrink-0" />
      <div className="min-w-0 flex-1">
        <div className="font-serif text-lg leading-snug break-words">{notice.title}</div>
        <div className="mt-0.5 break-words">{notice.text}</div>
        {notice.kind === 'won' && (
          <a href="#inbox" className="mt-1 inline-block font-medium underline" onClick={() => onDismiss(notice)}>
            查看包裹
          </a>
        )}
      </div>
      <button type="button" aria-label="關閉通知" className="-m-2 cursor-pointer p-2 text-xl leading-none opacity-75 hover:opacity-100" onClick={() => onDismiss(notice)}>
        ×
      </button>
    </div>
  )
}
