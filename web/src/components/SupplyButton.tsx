import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from '../api'
import coin from '../assets/coin.svg'
import type { Me, Viewer } from '../types'
import { formatGold, formatWait } from '../format'
import { errorMessage } from '../labels'

/** Claims the periodic gold supply, or shows how long until the next one. */
export function SupplyButton({ viewer, supply }: { viewer: Viewer; supply: Me['supply'] }) {
  const queryClient = useQueryClient()
  const claim = useMutation({
    mutationFn: () => api.claimSupply(viewer),
    // Also after a failure: the claim may have gone through anyway. Waiting for
    // the refetch keeps the button disabled until the new state is known.
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['me', viewer] }),
  })

  if (supply.wait_seconds > 0) {
    return (
      <span className="text-sm text-[#e6c99a]" data-testid="supply-wait">
        下次補給：{formatWait(supply.wait_seconds)}後
      </span>
    )
  }
  // The refetched state already explains a claim that came too early.
  const failed = claim.isError && !(claim.error instanceof ApiError && claim.error.code === 'supply_not_ready')
  return (
    <div className="flex items-center gap-2 text-sm">
      <button
        type="button"
        className="btn-gold flex items-center gap-1.5 px-3 pt-1.5 pb-2"
        disabled={claim.isPending}
        onClick={() => claim.mutate()}
        data-testid="claim-supply"
      >
        <img src={coin} alt="" className="size-5" />
        領取補給 +{formatGold(supply.amount)}
      </button>
      {failed && (
        <span role="alert" className="font-medium text-[#ffb3a3]">
          {errorMessage(claim.error)}
        </span>
      )}
    </div>
  )
}
