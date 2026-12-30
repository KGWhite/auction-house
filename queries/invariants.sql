-- Invariant (a): balances equal ledger sums.
-- name: InvBalanceMismatches :many
SELECT u.id AS user_id,
       u.gold_available,
       u.gold_frozen,
       COALESCE(l.avail, 0)::bigint  AS ledger_available,
       COALESCE(l.frozen, 0)::bigint AS ledger_frozen
FROM users u
LEFT JOIN (
    SELECT user_id, SUM(delta_available) AS avail, SUM(delta_frozen) AS frozen
    FROM gold_ledger
    GROUP BY user_id
) l ON l.user_id = u.id
WHERE u.gold_available <> COALESCE(l.avail, 0)
   OR u.gold_frozen    <> COALESCE(l.frozen, 0)
ORDER BY u.id;

-- Invariant (b): no negative balances.
-- name: InvNegativeBalances :many
SELECT id AS user_id, gold_available, gold_frozen
FROM users
WHERE gold_available < 0 OR gold_frozen < 0
ORDER BY id;

-- Invariant (c): gold conservation.
-- name: InvConservation :one
SELECT
    (SELECT COALESCE(SUM(gold_available + gold_frozen), 0) FROM users)::bigint                      AS total_held,
    (SELECT COALESCE(SUM(-delta_frozen), 0) FROM gold_ledger WHERE entry_type = 'spend')::bigint    AS total_spent,
    (SELECT COALESCE(SUM(delta_available), 0) FROM gold_ledger WHERE entry_type = 'grant')::bigint  AS total_granted;

-- Invariant (d), part 1: on an active auction, a user other than the top bidder
-- must have no outstanding frozen gold for it.
-- name: InvActiveNonTopFrozen :many
WITH net AS (
    SELECT b.auction_id, b.user_id, SUM(l.delta_frozen)::bigint AS net_frozen
    FROM bids b
    JOIN gold_ledger l
      ON l.user_id = b.user_id
     AND l.ref_type = 'bid'
     AND l.ref_id = b.id
     AND l.entry_type IN ('freeze', 'unfreeze')
    GROUP BY b.auction_id, b.user_id
)
SELECT a.id AS auction_id, n.user_id, n.net_frozen
FROM net n
JOIN auctions a ON a.id = n.auction_id
WHERE a.status = 'active'
  AND n.user_id IS DISTINCT FROM a.top_bidder_id
  AND n.net_frozen <> 0
ORDER BY a.id, n.user_id;

-- Invariant (d), part 2: the top bidder's outstanding frozen gold equals current_price.
-- name: InvActiveTopFrozen :many
WITH net AS (
    SELECT b.auction_id, b.user_id, SUM(l.delta_frozen)::bigint AS net_frozen
    FROM bids b
    JOIN gold_ledger l
      ON l.user_id = b.user_id
     AND l.ref_type = 'bid'
     AND l.ref_id = b.id
     AND l.entry_type IN ('freeze', 'unfreeze')
    GROUP BY b.auction_id, b.user_id
)
SELECT a.id AS auction_id, a.top_bidder_id::bigint AS user_id, a.current_price,
       COALESCE(n.net_frozen, 0)::bigint AS net_frozen
FROM auctions a
LEFT JOIN net n ON n.auction_id = a.id AND n.user_id = a.top_bidder_id
WHERE a.status = 'active'
  AND a.top_bidder_id IS NOT NULL
  AND COALESCE(n.net_frozen, 0) <> a.current_price
ORDER BY a.id;

-- Invariant (d), part 3: an active auction without a top bidder is still at its start price.
-- name: InvActiveNoBidderPrice :many
SELECT id AS auction_id, start_price, current_price
FROM auctions
WHERE status = 'active' AND top_bidder_id IS NULL AND current_price <> start_price
ORDER BY id;

-- Invariant (e): a settled auction has the item owned by the top bidder, or by
-- nobody once they sold it, and exactly one spend ledger entry equal to the final price.
-- name: InvSettledViolations :many
SELECT a.id AS auction_id,
       a.top_bidder_id,
       i.owner_id,
       a.current_price,
       COALESCE(s.cnt, 0)::bigint   AS spend_count,
       COALESCE(s.total, 0)::bigint AS spend_total
FROM auctions a
JOIN items i ON i.id = a.item_id
LEFT JOIN (
    SELECT ref_id, count(*) AS cnt, SUM(-delta_frozen) AS total
    FROM gold_ledger
    WHERE entry_type = 'spend' AND ref_type = 'auction'
    GROUP BY ref_id
) s ON s.ref_id = a.id
LEFT JOIN gold_ledger sale
    ON sale.user_id = a.top_bidder_id AND sale.entry_type = 'grant' AND sale.ref_type = 'sale' AND sale.ref_id = a.item_id
WHERE a.status = 'settled'
  AND (a.top_bidder_id IS NULL
       OR i.owner_id IS DISTINCT FROM CASE WHEN sale.id IS NULL THEN a.top_bidder_id END
       OR COALESCE(s.cnt, 0) <> 1
       OR COALESCE(s.total, 0) <> a.current_price)
ORDER BY a.id;

-- Invariant (e), extra: spend entries must belong to settled auctions.
-- name: InvOrphanSpends :many
SELECT l.id AS ledger_id, l.user_id, l.ref_id AS auction_id
FROM gold_ledger l
LEFT JOIN auctions a ON a.id = l.ref_id
WHERE l.entry_type = 'spend'
  AND (l.ref_type <> 'auction' OR a.id IS NULL OR a.status <> 'settled')
ORDER BY l.id;

-- Invariant (f), part 1: every freeze/unfreeze entry references a bid of the same user.
-- name: InvOrphanFreezes :many
SELECT l.id AS ledger_id, l.user_id, l.entry_type, l.delta_frozen, l.ref_type, l.ref_id
FROM gold_ledger l
LEFT JOIN bids b ON l.ref_type = 'bid' AND b.id = l.ref_id AND b.user_id = l.user_id
WHERE l.entry_type IN ('freeze', 'unfreeze')
  AND b.id IS NULL
ORDER BY l.id;

-- Invariant (f), part 2: a user's frozen gold is exactly the sum of the current
-- prices of the active auctions they lead. Whatever the other checks do not
-- look at (closed auctions, unexpected entry types) still shows up in this total.
-- The ledger sum is used because invariant (a) already ties it to the balance.
-- name: InvUnbackedFrozen :many
SELECT u.id AS user_id,
       COALESCE(l.frozen, 0)::bigint AS ledger_frozen,
       COALESCE(t.backed, 0)::bigint AS leading_total
FROM users u
LEFT JOIN (
    SELECT user_id, SUM(delta_frozen) AS frozen
    FROM gold_ledger
    GROUP BY user_id
) l ON l.user_id = u.id
LEFT JOIN (
    SELECT top_bidder_id, SUM(current_price) AS backed
    FROM auctions
    WHERE status = 'active' AND top_bidder_id IS NOT NULL
    GROUP BY top_bidder_id
) t ON t.top_bidder_id = u.id
WHERE COALESCE(l.frozen, 0) <> COALESCE(t.backed, 0)
ORDER BY u.id;

-- Invariant (g): the supply ledger entries of a player are numbered 1..supply_count.
-- The entries are unique per number, so the count and the range settle it.
-- name: InvSupplyMismatches :many
SELECT u.id AS user_id,
       u.supply_count,
       COALESCE(l.cnt, 0)::bigint AS ledger_count
FROM users u
LEFT JOIN (
    SELECT user_id, count(*) AS cnt, MIN(ref_id) AS first_ref, MAX(ref_id) AS last_ref
    FROM gold_ledger
    WHERE entry_type = 'grant' AND ref_type = 'supply'
    GROUP BY user_id
) l ON l.user_id = u.id
WHERE u.supply_count <> COALESCE(l.cnt, 0)
   OR (l.cnt > 0 AND (l.first_ref <> 1 OR l.last_ref <> u.supply_count))
ORDER BY u.id;

-- Invariant (h): a player's experience is exactly the gold they have spent.
-- name: InvXPMismatches :many
SELECT u.id AS user_id,
       u.xp,
       COALESCE(l.spent, 0)::bigint AS ledger_spent
FROM users u
LEFT JOIN (
    SELECT user_id, SUM(-delta_frozen) AS spent
    FROM gold_ledger
    WHERE entry_type = 'spend'
    GROUP BY user_id
) l ON l.user_id = u.id
WHERE u.xp <> COALESCE(l.spent, 0)
ORDER BY u.id;

-- Invariant (i): slaves wear equipment, in the slot of its type. The keys of
-- slave_equipment already guarantee the rest.
-- name: InvWornViolations :many
SELECT e.item_id, e.slave_id, e.slot, it.type AS item_type, st.type AS slave_type
FROM slave_equipment e
JOIN items i ON i.id = e.item_id
JOIN item_templates it ON it.id = i.template_id
JOIN items s ON s.id = e.slave_id
JOIN item_templates st ON st.id = s.template_id
WHERE it.type <> e.slot OR st.type <> 'slave'
ORDER BY e.item_id;

-- Invariant (j): the dungeon rewards of a player are those of floors 1..floor.
-- The entries are unique per floor, so the count and the range settle it.
-- name: InvDungeonMismatches :many
SELECT u.id AS user_id,
       COALESCE(p.floor, 0)::int  AS floor,
       COALESCE(l.cnt, 0)::bigint AS ledger_count
FROM users u
LEFT JOIN dungeon_progress p ON p.user_id = u.id
LEFT JOIN (
    SELECT user_id, count(*) AS cnt, MIN(ref_id) AS first_ref, MAX(ref_id) AS last_ref
    FROM gold_ledger
    WHERE entry_type = 'grant' AND ref_type = 'dungeon'
    GROUP BY user_id
) l ON l.user_id = u.id
WHERE COALESCE(p.floor, 0) <> COALESCE(l.cnt, 0)
   OR (l.cnt > 0 AND (l.first_ref <> 1 OR l.last_ref <> p.floor))
ORDER BY u.id;

-- Invariant (k): the expedition ledger entries of a player are numbered 1..expedition_count.
-- name: InvExpeditionMismatches :many
SELECT u.id AS user_id,
       COALESCE(p.expedition_count, 0)::bigint AS expedition_count,
       COALESCE(l.cnt, 0)::bigint              AS ledger_count
FROM users u
LEFT JOIN dungeon_progress p ON p.user_id = u.id
LEFT JOIN (
    SELECT user_id, count(*) AS cnt, MIN(ref_id) AS first_ref, MAX(ref_id) AS last_ref
    FROM gold_ledger
    WHERE entry_type = 'grant' AND ref_type = 'expedition'
    GROUP BY user_id
) l ON l.user_id = u.id
WHERE COALESCE(p.expedition_count, 0) <> COALESCE(l.cnt, 0)
   OR (l.cnt > 0 AND (l.first_ref <> 1 OR l.last_ref <> p.expedition_count))
ORDER BY u.id;

-- Invariant (l): only an item that the player won can have been sold, for less
-- than they paid. Invariant (e) checks that it has left them.
-- name: InvSaleViolations :many
SELECT l.id AS ledger_id, l.user_id, l.ref_id AS item_id, l.delta_available AS gold
FROM gold_ledger l
LEFT JOIN auctions a ON a.item_id = l.ref_id AND a.status = 'settled' AND a.top_bidder_id = l.user_id
WHERE l.ref_type = 'sale'
  AND (l.entry_type <> 'grant' OR a.id IS NULL OR l.delta_available >= a.current_price)
ORDER BY l.id;
