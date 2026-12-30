/** Not automatic: a reload would throw away a half typed bid or a running fight. */
export function NewVersion({ onDismiss }: { onDismiss: () => void }) {
  return (
    <div className="pointer-events-auto flex items-center gap-3 rounded-sm bg-wine px-4 py-3 text-sm text-[#fdf0d8] shadow-xl ring-2 ring-gold">
      <span className="flex-1">遊戲有新版本。</span>
      <button type="button" className="btn-gold px-4 py-2" onClick={() => location.reload()}>
        重新載入
      </button>
      <button type="button" className="cursor-pointer p-2 text-gold hover:underline" onClick={onDismiss}>
        稍後
      </button>
    </div>
  )
}
