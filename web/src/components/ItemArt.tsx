import { itemArt } from '../art'

/** The item's picture in an arched niche. Decorative: the name is always written next to it. */
export function ItemArt({ item, className }: { item: { name: string; type: string }; className: string }) {
  const { src, tier } = itemArt(item)
  return (
    <span className={`niche niche-${tier} ${className}`} aria-hidden="true">
      <img src={src} alt="" className="mt-[10%] w-[84%]" />
    </span>
  )
}
