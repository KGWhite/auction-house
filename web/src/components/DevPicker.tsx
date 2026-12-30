import type { User } from '../types'

interface Props {
  users: User[]
  impersonatedId: number | null
  onImpersonate: (id: number | null) => void
}

/** Development only: act as any player without logging in. */
export function DevPicker({ users, impersonatedId, onImpersonate }: Props) {
  return (
    <label className="flex items-center gap-2 text-sm">
      <span className="rounded-xs bg-gold px-2 py-0.5 text-xs font-bold text-ink">開發模式</span>
      <select
        className="field px-2 py-1"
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
  )
}
