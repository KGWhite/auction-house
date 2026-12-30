import { useEffect, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../api'
import { formatGold, parseAmount } from '../format'
import { TIME_BAND_LABELS, TIME_BAND_STYLES, bidAcceptedMessage, bidErrorMessage, bracketLabel, errorMessage, itemTypeLabel } from '../labels'
import { pickSlave } from '../compare'
import type { Auction, Item, Me, Roster, Slave, Viewer } from '../types'
import { CompareDialog, CompareLine, ComparePicker } from './Compare'
import { ItemArt } from './ItemArt'
import { StatLine } from './StatLine'

interface TableProps {
  auctions: Auction[]
  me: Me | undefined
  viewer: Viewer | null
  /** What the player owns, to compare auctions with. */
  roster: Roster | undefined
  slaveId: number | null
  onSelectSlave: (id: number) => void
}

export function AuctionTable({ auctions, me, viewer, roster, slaveId, onSelectSlave }: TableProps) {
  // The item itself: the dialog stays open when the auction ends and leaves the list.
  const [comparing, setComparing] = useState<Item | null>(null)
  const slave = pickSlave(roster, slaveId)
  return (
    <div className="slab overflow-x-auto">
      {roster && slave && roster.slaves.length > 1 && <ComparePicker slaves={roster.slaves} selected={slave} onSelect={onSelectSlave} />}
      {roster && comparing && <CompareDialog item={comparing} roster={roster} onClose={() => setComparing(null)} />}
      {/* Too narrow for five columns below lg: each row becomes a card there. */}
      <table className="block w-full text-left text-sm lg:table">
        <thead className="hidden bg-wine text-sm text-[#ffe6ae] lg:table-header-group">
          <tr>
            <th className="px-4 py-2.5 font-medium">物品</th>
            <th className="px-4 py-2.5 font-medium">目前價格 / 最低下一口價</th>
            <th className="px-4 py-2.5 font-medium">最高出價者</th>
            <th className="px-4 py-2.5 font-medium">剩餘時間</th>
            <th className="px-4 py-2.5 font-medium">出價</th>
          </tr>
        </thead>
        <tbody className="block lg:table-row-group divide-y divide-[#dccdaf]">
          {auctions.length === 0 ? (
            <tr className="block lg:table-row">
              <td colSpan={5} className="block lg:table-cell px-4 py-10 text-center text-ink-soft">
                目前沒有符合條件的拍賣
              </td>
            </tr>
          ) : (
            auctions.map((a) => <AuctionRow key={a.id} auction={a} me={me} viewer={viewer} roster={roster} slave={slave} onCompare={() => setComparing(a.item)} />)
          )}
        </tbody>
      </table>
    </div>
  )
}

interface RowProps {
  auction: Auction
  me: Me | undefined
  viewer: Viewer | null
  roster: Roster | undefined
  slave: Slave | undefined
  onCompare: () => void
}

function AuctionRow({ auction: a, me, viewer, roster, slave, onCompare }: RowProps) {
  return (
    <tr
      className={`grid grid-cols-[1fr_auto] gap-x-4 gap-y-3 p-4 align-middle lg:table-row ${
        a.is_mine ? 'bg-[#e3ead3]' : a.i_have_bid ? 'bg-[#fbe3c0]' : ''
      }`}
      data-testid={`auction-${a.id}`}
    >
      <td className="lg:px-4 lg:py-2">
        <div className="flex items-center gap-3.5">
          <ItemArt item={a.item} className="h-20 w-[4.25rem] lg:h-[4.25rem] lg:w-[3.75rem]" />
          <div>
            <div className="font-serif text-lg leading-snug">{a.item.name}</div>
            <div className="text-xs text-ink-soft">
              {itemTypeLabel(a.item.type)} · {a.item.level} 級
            </div>
            <StatLine stats={a.item.stats} />
            {roster && slave && <CompareLine item={a.item} slave={slave} roster={roster} onOpen={onCompare} />}
          </div>
        </div>
      </td>
      <td className="order-2 tabular-nums lg:px-4 lg:py-3">
        {a.has_bids ? (
          <>
            <div className="text-lg font-bold">
              <span className="mr-1 text-xs font-normal text-ink-soft lg:hidden">目前價格</span>
              {formatGold(a.current_price)}
            </div>
            <div className="text-xs text-ink-soft">最低下一口價 {formatGold(a.min_next_bid)}</div>
          </>
        ) : (
          <>
            <div className="text-lg font-bold">
              <span className="mr-1 text-xs font-normal text-ink-soft">起標價</span>
              {formatGold(a.current_price)}
            </div>
          </>
        )}
      </td>
      <td className="order-2 text-right lg:px-4 lg:py-3 lg:text-left">
        <TopBidder auction={a} />
      </td>
      <td className="order-1 text-right lg:px-4 lg:py-3 lg:text-left">
        <span className="mr-1 text-xs text-ink-soft lg:hidden">剩餘</span>
        <span className={`inline-block rounded-xs px-2.5 py-0.5 text-sm font-bold ring-1 ${TIME_BAND_STYLES[a.time_band]}`}>
          {TIME_BAND_LABELS[a.time_band]}
        </span>
      </td>
      <td className="order-3 col-span-2 lg:px-4 lg:py-3">
        <BidCell auction={a} me={me} viewer={viewer} />
      </td>
    </tr>
  )
}

function TopBidder({ auction: a }: { auction: Auction }) {
  if (a.is_mine) return <span className="font-bold text-laurel">你是最高者</span>
  if (a.i_have_bid) {
    return (
      <div>
        <span className="font-bold text-ember">你已被超越</span>
        {a.top_bidder_name && <div className="text-xs text-ink-soft">最高：{a.top_bidder_name}</div>}
      </div>
    )
  }
  if (!a.has_bids) return <span className="text-ink-soft">尚無出價</span>
  return <span>{a.top_bidder_name}</span>
}

// amount: the bid that a success message is about, while it was still the highest.
type Feedback = { kind: 'ok' | 'error'; text: string; amount?: number } | null

function BidCell({ auction: a, me, viewer }: { auction: Auction; me: Me | undefined; viewer: Viewer | null }) {
  const queryClient = useQueryClient()
  const [value, setValue] = useState(String(a.min_next_bid))
  const [dirty, setDirty] = useState(false)
  const [feedback, setFeedback] = useState<Feedback>(null)
  const clearTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  // Until the player edits the box, keep it at the current minimum next bid.
  useEffect(() => {
    if (!dirty) setValue(String(a.min_next_bid))
  }, [a.min_next_bid, dirty])
  useEffect(() => () => clearTimeout(clearTimer.current), [])

  const show = (f: Feedback) => {
    clearTimeout(clearTimer.current)
    setFeedback(f)
    if (f) clearTimer.current = setTimeout(() => setFeedback(null), 6000)
  }

  const bid = useMutation({
    mutationFn: (amount: number) => api.placeBid(viewer!, a.id, amount),
    onSuccess: async (res) => {
      setDirty(false)
      show({ kind: 'ok', text: bidAcceptedMessage(res), amount: res.current_price > res.amount ? undefined : res.amount })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['auctions'] }),
        queryClient.invalidateQueries({ queryKey: ['me'] }),
      ])
    },
    onError: async (err) => {
      if (err instanceof ApiError && err.code === 'bid_too_low' && err.minNextBid !== undefined) {
        setValue(String(err.minNextBid))
        setDirty(false)
      }
      show({ kind: 'error', text: bidErrorMessage(err) })
      // The price may have moved (or the auction ended): refresh the list as well.
      await queryClient.invalidateQueries({ queryKey: ['auctions'] })
    },
  })

  // The row leaves the list when the auction has ended, and the inbox notice tells who won.
  const settle = useMutation({
    mutationFn: () => api.settleNow(viewer!, a.id),
    onError: (err) => show({ kind: 'error', text: errorMessage(err) }),
    onSettled: () => Promise.all(['auctions', 'me', 'inbox'].map((key) => queryClient.invalidateQueries({ queryKey: [key] }))),
  })

  const submit = () => {
    const amount = parseAmount(value)
    if (amount === null) {
      show({ kind: 'error', text: '請輸入正整數金額' })
      return
    }
    bid.mutate(amount)
  }

  // After levelling up into the next bracket, auctions already joined stay open to the player.
  const wrongBracket = me !== undefined && me.level_bracket !== a.level_bracket && !a.i_have_bid
  const disabledReason = viewer === null ? '請先登入' : wrongBracket ? `僅限 ${bracketLabel(a.level_bracket)} 的玩家` : null
  // A success message must not outlive the lead it reports.
  const outdated = feedback?.amount !== undefined && a.current_price > feedback.amount
  const disabled = disabledReason !== null || a.is_mine || bid.isPending

  return (
    <div className="space-y-1">
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <input
          type="text"
          inputMode="numeric"
          aria-label={`對 ${a.item.name} 的出價金額`}
          className="field min-w-0 flex-1 px-3 py-2 text-right text-base tabular-nums lg:w-28 lg:flex-none lg:py-1.5"
          value={value}
          disabled={disabledReason !== null}
          onChange={(e) => {
            setValue(e.target.value)
            setDirty(true)
          }}
        />
        <button
          type="submit"
          disabled={disabled}
          className="btn min-w-20 px-5 pt-2 pb-2.5 text-base lg:px-4 lg:pt-1.5 lg:pb-2"
        >
          {bid.isPending ? '送出中…' : a.is_mine ? '領先中' : '出價'}
        </button>
      </form>
      {me?.tester && a.i_have_bid && (
        <button type="button" className="btn-plain w-full px-4 py-1.5 text-sm lg:w-auto" disabled={settle.isPending} onClick={() => settle.mutate()}>
          {settle.isPending ? '結標中…' : '立刻結標（測試）'}
        </button>
      )}
      {disabledReason && <div className="text-xs text-ink-soft">{disabledReason}</div>}
      {feedback && !outdated && (
        <div role="status" className={`text-xs ${feedback.kind === 'ok' ? 'font-medium text-laurel' : 'font-medium text-pompeii'}`}>
          {feedback.text}
        </div>
      )}
    </div>
  )
}
