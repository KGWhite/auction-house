import { useState } from 'react'
import type { Me, User, Viewer } from '../types'
import coin from '../assets/coin.svg'
import { formatGold } from '../format'
import { DevPicker } from './DevPicker'
import { GoldGuide } from './GoldGuide'
import { LevelProgress } from './LevelProgress'
import { PasswordDialog } from './PasswordDialog'
import { SupplyButton } from './SupplyButton'
import { useInstall } from '../pwa'

interface Props {
  player: User | null
  viewer: Viewer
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
  const install = useInstall()
  return (
    <header>
      <div className="arena flex h-28 items-center justify-center sm:h-44">
        <h1 className="tabula px-5 py-1.5 text-2xl tracking-[0.12em] sm:px-8 sm:py-2 sm:text-4xl">競技場拍賣行</h1>
      </div>
      <div className="meander" />
      <div className="on-dark bg-wine text-[#fdf0d8]">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-6 gap-y-3 px-4 py-3">
          {devMode && <DevPicker users={users} impersonatedId={impersonatedId} onImpersonate={onImpersonate} />}

          {player && impersonatedId === null && (
            <div className="flex items-center gap-3 text-sm">
              <span className="font-semibold" data-testid="player-name">
                {player.name}
              </span>
              {me?.tester && <span className="rounded-xs bg-gold px-2 py-0.5 text-xs font-bold text-ink">測試模式</span>}
              <button
                type="button"
                className="cursor-pointer text-gold underline-offset-4 hover:underline"
                onClick={() => setChangingPassword(true)}
              >
                更改密碼
              </button>
              {install && (
                <button type="button" className="cursor-pointer text-gold underline-offset-4 hover:underline" onClick={install}>
                  安裝遊戲
                </button>
              )}
              {changingPassword && <PasswordDialog playerName={player.name} onClose={() => setChangingPassword(false)} />}
              <button
                type="button"
                className="cursor-pointer text-gold underline-offset-4 hover:underline disabled:opacity-50"
                disabled={loggingOut}
                onClick={onLogout}
              >
                登出
              </button>
            </div>
          )}

          {me && <LevelProgress level={me.level} xp={me.xp} />}

          {me && <SupplyButton key={`${viewer.id}:${viewer.impersonated}`} viewer={viewer} supply={me.supply} />}
          {me && <GoldGuide supply={me.supply} />}

          <dl className="flex w-full flex-wrap items-center justify-between gap-x-6 text-sm sm:ml-auto sm:w-auto">
            <div className="flex items-baseline gap-1.5">
              <dt className="text-[#e6c99a]">可用金幣</dt>
              <dd className="flex items-center gap-1 text-base leading-none font-bold tabular-nums text-gold" data-testid="gold-available">
                <img src={coin} alt="" className="relative top-px size-4" />
                {me ? formatGold(me.gold_available) : '—'}
              </dd>
            </div>
            <div className="flex items-baseline gap-1.5">
              <dt className="text-[#e6c99a]">凍結金幣</dt>
              <dd className="text-base font-bold tabular-nums" data-testid="gold-frozen">
                {me ? formatGold(me.gold_frozen) : '—'}
              </dd>
            </div>
          </dl>
        </div>
      </div>
    </header>
  )
}
