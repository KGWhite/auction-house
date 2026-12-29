import { useState } from 'react'
import type { Me, User, Viewer } from '../types'
import { formatGold } from '../format'
import { PasswordDialog } from './PasswordDialog'
import { SupplyButton } from './SupplyButton'

interface Props {
  player: User | null
  viewer: Viewer | null
  me: Me | undefined
  devMode: boolean
  users: User[] // players that can be impersonated; only filled in dev mode
  impersonatedId: number | null
  loggingOut: boolean
  onImpersonate: (id: number | null) => void
  onLogout: () => void
}

export function StatusBar({ player, viewer, me, devMode, users, impersonatedId, loggingOut, onImpersonate, onLogout }: Props) {
  const [changingPassword, setChangingPassword] = useState(false)
  return (
    <header className="border-b border-slate-200 bg-white shadow-sm">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-6 gap-y-3 px-4 py-3">
        <h1 className="text-xl font-bold tracking-wide">拍賣行</h1>

        {devMode && (
          <label className="flex items-center gap-2 text-sm">
            <span className="rounded bg-amber-100 px-2 py-0.5 text-xs font-semibold text-amber-800 ring-1 ring-amber-200">
              開發模式
            </span>
            <select
              className="rounded border border-slate-300 bg-white px-2 py-1"
              value={impersonatedId ?? ''}
              onChange={(e) => onImpersonate(e.target.value === '' ? null : Number(e.target.value))}
              aria-label="扮演玩家"
            >
              <option value="">不扮演玩家</option>
              {users.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.name}（{u.level} 級）
                </option>
              ))}
            </select>
          </label>
        )}

        {player && impersonatedId === null && (
          <div className="flex items-center gap-3 text-sm">
            <span data-testid="player-name">
              <span className="font-semibold">{player.name}</span>（{player.level} 級）
            </span>
            <button type="button" className="text-indigo-600 hover:underline" onClick={() => setChangingPassword(true)}>
              更改密碼
            </button>
            {changingPassword && <PasswordDialog playerName={player.name} onClose={() => setChangingPassword(false)} />}
            <button
              type="button"
              className="text-indigo-600 hover:underline disabled:text-slate-400"
              disabled={loggingOut}
              onClick={onLogout}
            >
              登出
            </button>
          </div>
        )}

        {viewer && me && <SupplyButton key={`${viewer.id}:${viewer.impersonated}`} viewer={viewer} supply={me.supply} />}

        <dl className="ml-auto flex flex-wrap items-center gap-x-6 gap-y-1 text-sm">
          <div className="flex items-baseline gap-1.5">
            <dt className="text-slate-500">可用金幣</dt>
            <dd className="font-semibold tabular-nums text-emerald-700" data-testid="gold-available">
              {me ? formatGold(me.gold_available) : '—'}
            </dd>
          </div>
          <div className="flex items-baseline gap-1.5">
            <dt className="text-slate-500">凍結金幣</dt>
            <dd className="font-semibold tabular-nums text-sky-700" data-testid="gold-frozen">
              {me ? formatGold(me.gold_frozen) : '—'}
            </dd>
          </div>
          <div className="flex items-baseline gap-1.5">
            <dt className="text-slate-500">包裹</dt>
            <dd className="font-semibold tabular-nums" data-testid="inbox-count">
              {me ? me.inbox_count : '—'}
            </dd>
          </div>
        </dl>
      </div>
    </header>
  )
}
