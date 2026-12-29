import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api } from '../api'
import { errorMessage } from '../labels'
import type { User } from '../types'

type Mode = 'login' | 'register'

const inputClass = 'field mt-1 w-full px-3 py-2.5 text-base'

export function AuthPanel({ onLoggedIn }: { onLoggedIn: (player: User) => void }) {
  const [mode, setMode] = useState<Mode>('login')
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')

  const submit = useMutation({
    mutationFn: () => api[mode](name, password),
    onSuccess: (res) => onLoggedIn(res.player),
  })

  const isLogin = mode === 'login'
  const switchMode = () => {
    setMode(isLogin ? 'register' : 'login')
    submit.reset()
  }

  return (
    <section className="slab mx-auto max-w-sm p-6">
      <h2 className="font-serif text-2xl">{isLogin ? '登入' : '建立帳號'}</h2>
      <form
        className="mt-4 space-y-4 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          submit.mutate()
        }}
      >
        <label className="block">
          <span className="font-medium">玩家名稱</span>
          <input className={inputClass} value={name} onChange={(e) => setName(e.target.value)} autoComplete="username" required />
          {!isLogin && <span className="mt-1 block text-xs text-ink-soft">2–20 個字，其他玩家會看到</span>}
        </label>
        <label className="block">
          <span className="font-medium">密碼</span>
          <input
            className={inputClass}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={isLogin ? 'current-password' : 'new-password'}
            minLength={isLogin ? undefined : 8}
            required
          />
          <span className="mt-1 block text-xs text-ink-soft">{isLogin ? '忘記密碼？請聯絡管理員重設' : '至少 8 個字'}</span>
        </label>
        {submit.isError && (
          <p role="alert" className="font-medium text-pompeii">
            {errorMessage(submit.error)}
          </p>
        )}
        <button
          type="submit"
          disabled={submit.isPending}
          className="btn w-full px-3 py-3 text-base"
        >
          {submit.isPending ? '處理中…' : isLogin ? '登入' : '建立帳號並登入'}
        </button>
      </form>
      <button type="button" className="mt-4 text-sm cursor-pointer font-medium text-pompeii underline underline-offset-4" onClick={switchMode}>
        {isLogin ? '還沒有帳號？建立一個' : '已經有帳號？登入'}
      </button>
    </section>
  )
}
