import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api } from '../api'
import { errorMessage } from '../labels'

const inputClass = 'mt-1 w-full rounded border border-slate-300 px-3 py-2'

export function PasswordDialog({ playerName, onClose }: { playerName: string; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [repeated, setRepeated] = useState('')
  const change = useMutation({ mutationFn: () => api.changePassword(current, next) })
  const mismatch = repeated !== '' && repeated !== next

  useEffect(() => {
    const d = dialog.current
    d?.showModal()
    return () => d?.close()
  }, [])

  return (
    <dialog
      ref={dialog}
      aria-labelledby="password-dialog-title"
      className="m-auto w-full max-w-sm rounded-lg bg-white p-6 shadow-xl backdrop:bg-slate-900/40"
      onCancel={(e) => {
        e.preventDefault() // unmounting closes it
        onClose()
      }}
    >
      <h2 id="password-dialog-title" className="text-lg font-semibold">
        更改密碼
      </h2>
      {change.isSuccess ? (
        <div className="mt-4 space-y-4 text-sm">
          <p role="status" className="text-emerald-700">
            密碼已更改，其他裝置都已登出。
          </p>
          <button type="button" className="w-full rounded bg-indigo-600 px-3 py-2 font-medium text-white hover:bg-indigo-500" onClick={onClose}>
            完成
          </button>
        </div>
      ) : (
        <form
          className="mt-4 space-y-4 text-sm"
          onSubmit={(e) => {
            e.preventDefault()
            if (next === repeated) change.mutate()
          }}
        >
          {/* Tells password managers which account this is. */}
          <input type="text" value={playerName} autoComplete="username" readOnly hidden />
          <label className="block">
            <span className="text-slate-600">目前的密碼</span>
            <input className={inputClass} type="password" value={current} onChange={(e) => setCurrent(e.target.value)} autoComplete="current-password" required />
          </label>
          <label className="block">
            <span className="text-slate-600">新密碼</span>
            <input className={inputClass} type="password" value={next} onChange={(e) => setNext(e.target.value)} autoComplete="new-password" minLength={8} required />
            <span className="mt-1 block text-xs text-slate-500">至少 8 個字</span>
          </label>
          <label className="block">
            <span className="text-slate-600">再輸入一次新密碼</span>
            <input className={inputClass} type="password" value={repeated} onChange={(e) => setRepeated(e.target.value)} autoComplete="new-password" required />
          </label>
          {(mismatch || change.isError) && (
            <p role="alert" className="text-red-600">
              {mismatch ? '兩次輸入的新密碼不同' : errorMessage(change.error)}
            </p>
          )}
          <p className="text-xs text-slate-500">更改後，其他裝置會被登出，這台裝置保持登入。</p>
          <div className="flex gap-3">
            <button type="button" className="flex-1 rounded border border-slate-300 px-3 py-2 hover:bg-slate-50" onClick={onClose}>
              取消
            </button>
            <button
              type="submit"
              disabled={change.isPending || mismatch}
              className="flex-1 rounded bg-indigo-600 px-3 py-2 font-medium text-white transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:bg-slate-300"
            >
              {change.isPending ? '處理中…' : '更改密碼'}
            </button>
          </div>
        </form>
      )}
    </dialog>
  )
}
