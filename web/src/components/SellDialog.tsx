import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, isOutcomeUnknown } from '../api'
import { useTeam } from '../changes'
import { formatGold } from '../format'
import { errorMessage, itemTypeLabel } from '../labels'
import { sellWarnings } from '../sell'
import type { Item, Roster, Viewer } from '../types'
import { Dialog } from './Dialog'
import { ItemArt } from './ItemArt'
import { StatLine } from './StatLine'

interface Props {
  viewer: Viewer
  item: Item & { id: number }
  price: number
  roster: Roster
  onSold: (name: string, gold: number) => void
  onClose: () => void
}

/** Shows what selling an item brings and what goes with it, and sells it after one more tap. */
export function SellDialog({ viewer, item, price, roster, onSold, onClose }: Props) {
  const queryClient = useQueryClient()
  const reload = () => Promise.all(['inbox', 'roster', 'dungeon'].map((name) => queryClient.invalidateQueries({ queryKey: [name, viewer] })))
  const sell = useMutation({
    mutationFn: () => api.sell(viewer, item.id),
    onSuccess: async (res) => {
      onSold(item.name, res.gold)
      // The inbox after the count of its items: something won in between then
      // changes the count once more, and is noticed.
      await queryClient.refetchQueries({ queryKey: ['me', viewer] })
      await reload()
      onClose()
    },
    onError: reload,
  })
  const isSlave = item.type === 'slave'
  // Only the dungeon knows who is on the team.
  const dungeon = useQuery({ queryKey: ['dungeon', viewer], queryFn: () => api.dungeon(viewer), enabled: isSlave })
  const { team } = useTeam(viewer, dungeon.data)
  const warnings = isSlave ? sellWarnings(item.id, roster, team, dungeon.data?.starter_available ?? false) : []

  return (
    <Dialog title={`賣出「${item.name}」？`} subtitle={`${item.level} 級${itemTypeLabel(item.type)}`} onClose={onClose}>
      <div className="space-y-4 overflow-y-auto px-4 py-4">
        <div className="flex items-center gap-4">
          <ItemArt item={item} className="h-20 w-17" />
          <div>
            <p>
              你會得到 <strong className="text-2xl tabular-nums">{formatGold(price)}</strong> 金幣
            </p>
            <StatLine stats={item.stats} />
          </div>
        </div>
        {warnings.length > 0 && (
          <ul className="space-y-1 border-l-4 border-ember bg-[#fff1d6] px-3 py-2 text-sm" data-testid="sell-warnings">
            {warnings.map((w) => (
              <li key={w}>{w}</li>
            ))}
          </ul>
        )}
        <p className="text-sm text-ink-soft">賣出後無法取回。</p>
        {sell.isError && (
          <p role="alert" className="text-sm font-medium text-pompeii">
            {isOutcomeUnknown(sell.error) ? '無法確認是否賣出，可以再按一次，不會重複計算' : errorMessage(sell.error)}
          </p>
        )}
        <div className="flex gap-3">
          <button type="button" className="btn-plain flex-1 px-3 py-2.5" onClick={onClose}>
            取消
          </button>
          <button type="button" className="btn flex-1 px-3 py-2.5 disabled:opacity-60" disabled={sell.isPending || (isSlave && dungeon.isPending)} onClick={() => sell.mutate()}>
            {sell.isPending ? '處理中…' : '確定賣出'}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
