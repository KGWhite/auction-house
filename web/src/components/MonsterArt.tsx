import { monsterArt } from '../art'

/** A monster in the same arched niche as slaves and items. Decorative: the name is always written next to it. */
export function MonsterArt({ art, className }: { art: string; className: string }) {
  return (
    <span className={`niche niche-figure ${art.endsWith('-boss') ? 'niche-3' : 'niche-2'} ${className}`} aria-hidden="true">
      <img src={monsterArt(art)} alt="" className="w-full" />
    </span>
  )
}
