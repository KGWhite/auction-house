import { useEffect, useRef, useState } from 'react'
import { formatGold, formatWait } from '../format'
import type { Me } from '../types'
import { showView } from '../view'

/** A link that opens the list of everything that earns gold. */
export function GoldGuide({ supply }: { supply: Me['supply'] }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" className="cursor-pointer text-sm text-gold underline-offset-4 hover:underline" onClick={() => setOpen(true)}>
        如何賺金幣
      </button>
      {open && <Guide supply={supply} onClose={() => setOpen(false)} />}
    </>
  )
}

function Guide({ supply, onClose }: { supply: Me['supply']; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = dialog.current
    d?.showModal()
    return () => d?.close()
  }, [])

  return (
    <dialog
      ref={dialog}
      aria-labelledby="gold-guide-title"
      className="slab m-auto w-[calc(100%-1.5rem)] max-w-md p-6 text-ink backdrop:bg-[#1c0a10]/65"
      onCancel={(e) => {
        e.preventDefault() // unmounting closes it
        onClose()
      }}
    >
      <h2 id="gold-guide-title" className="font-serif text-2xl">
        如何賺金幣
      </h2>
      <dl className="mt-4 space-y-3 text-sm [&_dd]:mt-0.5 [&_dt]:text-base [&_dt]:font-bold">
        <div>
          <dt>領取補給</dt>
          <dd>
            每 {formatWait(supply.interval_seconds)}一次，你現在每次 {formatGold(supply.amount)} 金幣，等級越高越多。沒領不會累積，記得回來領。
          </dd>
        </div>
        <div>
          <dt>挑戰地下城新樓層</dt>
          <dd>每一層第一次通關都有獎金，首領加倍。</dd>
        </div>
        <div>
          <dt>遠征</dt>
          <dd>重複打已通關的樓層，樓層越高金幣越多。次數會隨時間恢復。</dd>
        </div>
        <div>
          <dt>賣出用不到的物品</dt>
          <dd>裝備可以在「包裹」賣出，奴隸在「包裹」或「奴隸」頁都可以。賣價依起標價計算，會低於你得標的花費。</dd>
        </div>
      </dl>
      <p className="mt-4 border-t border-[#dccdaf] pt-3 text-sm text-ink-soft">標下更好的奴隸和裝備，就能打更高的樓層。出價被超越時，凍結的金幣會全部退回。</p>
      <div className="mt-5 flex gap-3">
        <button type="button" className="btn-plain flex-1 px-3 py-2.5" onClick={onClose}>
          關閉
        </button>
        <button
          type="button"
          className="btn flex-1 px-3 py-2.5"
          onClick={() => {
            onClose()
            showView('dungeon')
          }}
        >
          前往地下城
        </button>
      </div>
    </dialog>
  )
}
