import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api } from '../api'
import { errorMessage } from '../labels'
import type { User } from '../types'

type Mode = 'login' | 'register'

const inputClass = 'mt-1 w-full rounded border border-slate-300 px-3 py-2'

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
    <section className="mx-auto max-w-sm rounded-lg bg-white p-6 shadow-sm ring-1 ring-slate-200">
      <h2 className="text-lg font-semibold">{isLogin ? '登入' : '建立帳號'}</h2>
      <form
        className="mt-4 space-y-4 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          submit.mutate()
        }}
      >
        <label className="block">
          <span className="text-slate-600">玩家名稱</span>
          <input className={inputClass} value={name} onChange={(e) => setName(e.target.value)} autoComplete="username" required />
          {!isLogin && <span className="mt-1 block text-xs text-slate-500">2–20 個字，其他玩家會看到</span>}
        </label>
        <label className="block">
          <span className="text-slate-600">密碼</span>
          <input
            className={inputClass}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={isLogin ? 'current-password' : 'new-password'}
            minLength={isLogin ? undefined : 8}
            required
          />
          <span className="mt-1 block text-xs text-slate-500">{isLogin ? '忘記密碼？請聯絡管理員重設' : '至少 8 個字'}</span>
        </label>
        {submit.isError && (
          <p role="alert" className="text-red-600">
            {errorMessage(submit.error)}
          </p>
        )}
        <button
          type="submit"
          disabled={submit.isPending}
          className="w-full rounded bg-indigo-600 px-3 py-2 font-medium text-white transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:bg-slate-300"
        >
          {submit.isPending ? '處理中…' : isLogin ? '登入' : '建立帳號並登入'}
        </button>
      </form>
      <button type="button" className="mt-4 text-sm text-indigo-600 hover:underline" onClick={switchMode}>
        {isLogin ? '還沒有帳號？建立一個' : '已經有帳號？登入'}
      </button>
    </section>
  )
}
