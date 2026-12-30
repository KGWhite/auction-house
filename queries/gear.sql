-- Everything a player owns, best first, which slave wears it, and what its
-- auction started at (null for what was never auctioned).
-- name: ListOwnedItems :many
SELECT i.id, i.level, t.name, t.type, t.attack, t.defense, t.agility, e.slave_id, a.start_price
FROM items i
JOIN item_templates t ON t.id = i.template_id
LEFT JOIN slave_equipment e ON e.item_id = i.id
LEFT JOIN auctions a ON a.item_id = i.id
WHERE i.owner_id = sqlc.arg(owner_id)::bigint
ORDER BY i.level DESC, t.min_level DESC, i.id;

-- name: GetOwnedItemType :one
SELECT t.type
FROM items i
JOIN item_templates t ON t.id = i.template_id
WHERE i.id = sqlc.arg(item_id) AND i.owner_id = sqlc.arg(owner_id)::bigint;

-- name: TakeOffItem :exec
DELETE FROM slave_equipment WHERE item_id = $1;

-- name: ClearSlot :exec
DELETE FROM slave_equipment WHERE slave_id = $1 AND slot = $2;

-- name: ClearSlave :exec
DELETE FROM slave_equipment WHERE slave_id = $1;

-- name: PutOnItem :exec
INSERT INTO slave_equipment (item_id, slave_id, owner_id, slot)
VALUES ($1, $2, $3, $4);

-- What selling an item depends on; the start price is null for what was never auctioned.
-- name: GetItemForSale :one
SELECT t.type, a.start_price, e.slave_id
FROM items i
JOIN item_templates t ON t.id = i.template_id
LEFT JOIN auctions a ON a.item_id = i.id
LEFT JOIN slave_equipment e ON e.item_id = i.id
WHERE i.id = sqlc.arg(item_id) AND i.owner_id = sqlc.arg(owner_id)::bigint;

-- What the player got for an item they have already sold.
-- name: GetSaleGold :one
SELECT delta_available FROM gold_ledger
WHERE user_id = sqlc.arg(user_id) AND entry_type = 'grant' AND ref_type = 'sale' AND ref_id = sqlc.arg(item_id);
