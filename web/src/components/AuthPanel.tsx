import { useEffect, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api } from '../api'
import { errorMessage } from '../labels'
import type { User } from '../types'
import { navigate, type AuthMode } from '../view'

const inputClass = 'field mt-1 w-full px-3 py-2.5 text-base'

interface Props {
  mode: AuthMode
  sessionEnded: boolean // the player was in the game until now, and did not log out here
  onLoggedIn: (player: User) => void
}

export function AuthPanel({ mode, sessionEnded, onLoggedIn }: Props) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')

  const submit = useMutation({
    mutationFn: () => api[mode](name, password),
    onSuccess: (res) => onLoggedIn(res.player),
  })

  const isLogin = mode === 'login'
  const title = isLogin ? '登入' : '建立帳號'
  const otherPage = isLogin ? '/register' : '/login'

  useEffect(() => {
    const before = document.title
    document.title = `${title} - ${before}`
    return () => {
      document.title = before
    }
  }, [title])

  // Also when the back button switches the page.
  const { reset } = submit
  useEffect(() => reset(), [mode, reset])

  return (
    <section className="slab p-6">
      <h2 className="font-serif text-2xl">{title}</h2>
      {sessionEnded && isLogin && (
        <p role="status" className="mt-3 text-sm font-medium text-ember">
          你已被登出，請重新登入。
        </p>
      )}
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
      <a
        href={otherPage}
        className="mt-4 inline-block text-sm font-medium text-pompeii underline underline-offset-4"
        onClick={(e) => {
          if (e.ctrlKey || e.metaKey || e.shiftKey) return // opens a new tab or window
          e.preventDefault()
          navigate(otherPage + window.location.hash, 'push')
        }}
      >
        {isLogin ? '還沒有帳號？建立一個' : '已經有帳號？登入'}
      </a>
    </section>
  )
}
