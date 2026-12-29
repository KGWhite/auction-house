export type TimeBand = 'very_short' | 'short' | 'medium' | 'long' | 'very_long'

export interface Stats {
  attack: number
  defense: number
  agility: number
}

export interface Item {
  name: string
  type: string // an equipment slot or 'slave'
  level: number
  stats: Stats
}

export interface Auction {
  id: number
  item: Item
  level_bracket: number
  current_price: number
  min_next_bid: number
  top_bidder_name: string | null
  is_mine: boolean
  i_have_bid: boolean
  has_bids: boolean
  time_band: TimeBand
  status: string
}

/** The pushed part of an auction: what can change and is the same for every viewer. */
export type AuctionChange = Pick<Auction, 'id' | 'current_price' | 'min_next_bid' | 'top_bidder_name' | 'time_band' | 'status'>

export interface User {
  id: number
  name: string
  level: number
  level_bracket: number
}

/** Who requests act as. Impersonation works only when the API runs with APP_ENV=dev. */
export interface Viewer {
  id: number
  impersonated: boolean
}

export interface Session {
  player: User | null
  dev_mode: boolean
}

export interface Me extends User {
  gold_available: number
  gold_frozen: number
  inbox_count: number
  /** Experience since the last level-up; needed is null at the last level. */
  xp: { current: number; needed: number | null }
  /** The periodic gold supply; wait_seconds is 0 when it can be claimed. */
  supply: { amount: number; wait_seconds: number }
}

export interface InboxItem {
  id: number
  message: string
  created_at: string
  auction_id: number | null
  item: (Item & { id: number }) | null
  price_paid: number | null
}

export interface Slave {
  id: number
  name: string
  level: number
  base: Stats
  /** With the equipment it wears. */
  total: Stats
}

export interface Equipment extends Item {
  id: number
  /** The slave that wears it. */
  slave_id: number | null
}

export interface Roster {
  slaves: Slave[]
  equipment: Equipment[]
}

export interface BidResponse {
  bid_id: number
  auction_id: number
  amount: number
  current_price: number
  min_next_bid: number
  replayed: boolean
}

export type SortKey = 'ending' | 'price_asc' | 'price_desc' | 'level_desc'

export interface Filters {
  bracket: number | 'all'
  type: string // '' means all types, 'equipment' all but slaves
  sort: SortKey
}
