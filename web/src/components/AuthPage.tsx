import type { ReactNode } from 'react'

/** The page in front of the game: nothing but the arena and what is put before it. */
export function AuthPage({ children }: { children: ReactNode }) {
  return (
    <main className="arena flex min-h-dvh flex-col items-center gap-7 px-4 pt-10 pb-10 sm:gap-10 sm:pt-[12dvh]">
      <h1 className="tabula px-5 py-1.5 text-2xl tracking-[0.12em] sm:px-8 sm:py-2 sm:text-4xl">競技場拍賣行</h1>
      <div className="w-full max-w-sm space-y-4">{children}</div>
    </main>
  )
}
