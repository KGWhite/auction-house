-- +goose Up

-- Slaves are won at auction like equipment and are a type of item. The stats
-- are those of the template; an item's own stats grow with its level (see
-- gear.Stats.At). internal/item/templates.go holds the same numbers for new
-- databases.
ALTER TABLE item_templates
    DROP CONSTRAINT item_templates_type_check,
    ADD CONSTRAINT item_templates_type_check
        CHECK (type IN ('weapon', 'shield', 'armor', 'helmet', 'gloves', 'boots', 'ring', 'amulet', 'slave')),
    ADD COLUMN attack  int NOT NULL DEFAULT 0 CHECK (attack >= 0),
    ADD COLUMN defense int NOT NULL DEFAULT 0 CHECK (defense >= 0),
    ADD COLUMN agility int NOT NULL DEFAULT 0 CHECK (agility >= 0);

-- Items that already exist get their stats through their template: the best
-- tier that the template's min_level reaches.
UPDATE item_templates t
SET (attack, defense, agility) = (
    SELECT v.attack, v.defense, v.agility
    FROM (VALUES
        ('weapon', 1, 60, 0, 0),
        ('weapon', 15, 105, 0, 0),
        ('weapon', 30, 175, 0, 0),
        ('weapon', 50, 280, 0, 0),
        ('shield', 1, 0, 35, 0),
        ('shield', 15, 0, 60, 0),
        ('shield', 30, 0, 100, 0),
        ('shield', 50, 0, 160, 0),
        ('armor', 1, 0, 40, 0),
        ('armor', 15, 0, 70, 0),
        ('armor', 30, 0, 120, 0),
        ('armor', 50, 0, 190, 0),
        ('helmet', 1, 0, 20, 0),
        ('helmet', 15, 0, 35, 0),
        ('helmet', 30, 0, 60, 0),
        ('helmet', 50, 0, 95, 0),
        ('gloves', 1, 15, 0, 10),
        ('gloves', 15, 25, 0, 20),
        ('gloves', 30, 45, 0, 30),
        ('gloves', 50, 70, 0, 50),
        ('boots', 1, 0, 0, 30),
        ('boots', 15, 0, 0, 55),
        ('boots', 30, 0, 0, 90),
        ('boots', 50, 0, 0, 145),
        ('ring', 1, 15, 0, 20),
        ('ring', 15, 25, 0, 35),
        ('ring', 30, 45, 0, 60),
        ('ring', 50, 70, 0, 95),
        ('amulet', 1, 10, 10, 10),
        ('amulet', 15, 20, 20, 20),
        ('amulet', 30, 30, 30, 30),
        ('amulet', 50, 50, 50, 50)
    ) AS v (type, min_level, attack, defense, agility)
    WHERE v.type = t.type AND v.min_level <= GREATEST(t.min_level, 1)
    ORDER BY v.min_level DESC
    LIMIT 1
)
WHERE t.type <> 'slave';

-- A database that has been seeded gets the slaves here; an empty one gets them
-- from the seed. They already exist if this migration was rolled back.
MERGE INTO item_templates t
USING (
    SELECT v.*
    FROM (VALUES
        ('見習劍鬥士', 150, 1, 60, 30, 40),
        ('見習盾鬥士', 150, 1, 30, 70, 30),
        ('見習網鬥士', 150, 1, 40, 30, 60),
        ('雙劍鬥士', 390, 15, 105, 50, 70),
        ('重盾鬥士', 390, 15, 50, 120, 50),
        ('三叉戟士', 390, 15, 70, 50, 105),
        ('赤焰劍豪', 950, 30, 175, 85, 115),
        ('鐵壁衛士', 950, 30, 85, 200, 85),
        ('疾影獵手', 950, 30, 115, 85, 175),
        ('不敗劍王', 2200, 50, 280, 140, 185),
        ('鋼鐵巨像', 2200, 50, 140, 320, 140),
        ('海神之戟', 2200, 50, 185, 140, 280)
    ) AS v (name, base_value, min_level, attack, defense, agility)
    WHERE EXISTS (SELECT 1 FROM item_templates)
) s ON t.type = 'slave' AND t.name = s.name
WHEN MATCHED THEN
    UPDATE SET attack = s.attack, defense = s.defense, agility = s.agility
WHEN NOT MATCHED THEN
    INSERT (name, type, base_value, min_level, attack, defense, agility)
    VALUES (s.name, 'slave', s.base_value, s.min_level, s.attack, s.defense, s.agility);

-- Also the index for listing what a player owns.
ALTER TABLE items ADD CONSTRAINT items_owner_id_key UNIQUE (owner_id, id);

-- What each slave wears. The keys allow an item to be worn once and a slave to
-- wear one item per slot. Both foreign keys include the owner, so a slave can
-- only wear what its own owner has, and an item in use cannot change hands.
CREATE TABLE slave_equipment (
    item_id  bigint PRIMARY KEY,
    slave_id bigint NOT NULL,
    owner_id bigint NOT NULL,
    slot     text   NOT NULL CHECK (slot IN ('weapon', 'shield', 'armor', 'helmet', 'gloves', 'boots', 'ring', 'amulet')), -- the item's type
    UNIQUE (slave_id, slot),
    FOREIGN KEY (owner_id, item_id) REFERENCES items (owner_id, id),
    FOREIGN KEY (owner_id, slave_id) REFERENCES items (owner_id, id)
);

-- +goose Down

-- Slaves that have been auctioned are part of the ledger's history, so they
-- stay, and the old check is only applied to new rows.
DROP TABLE slave_equipment;
ALTER TABLE items DROP CONSTRAINT items_owner_id_key;
ALTER TABLE item_templates
    DROP COLUMN agility,
    DROP COLUMN defense,
    DROP COLUMN attack,
    DROP CONSTRAINT item_templates_type_check,
    ADD CONSTRAINT item_templates_type_check
        CHECK (type IN ('weapon', 'shield', 'armor', 'helmet', 'gloves', 'boots', 'ring', 'amulet')) NOT VALID;
