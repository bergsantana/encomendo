-- Store styles and the hero (Capa) of the store page (ADR 0036, Data).
--
-- Six nullable columns on storefronts; every existing row reads as Padrão
-- with the store's own name and description in the hero, so nothing is
-- backfilled.
--
--   - presentation_key has the shape of a template key and no allow-list:
--     the Go registry (domain/portal Presentations) is the one list, and a
--     retired key must still load and fall back to Padrão (ADR 0036,
--     "Reading is lenient").
--   - hero_title and hero_text are plain, single-line text. The control
--     check is an explicit, locale-free class that mirrors
--     portal.NormalizeHero: the C0 controls (a line break and a tab
--     included), DEL, the C1 controls (U+0085 among them) and U+2028 and
--     U+2029. [[:cntrl:]] would depend on the database's locale and misses
--     the last two.
--   - The focal point belongs to the cover photo: both axes or neither.
--
-- RLS: the policies of 0020 (tenant_read, staff_insert, staff_update) and
-- the store page fence of 0021 ("storefronts": "r") cover the whole row, so
-- the new columns need no policy of their own and, holding no reference to
-- another table, no composite key. The audit trigger already records them.
--
-- Grants: encomendo_app inserts with a table-wide grant (0020), so the
-- first save already writes these columns; it gets UPDATE on them, as on
-- the other columns staff edit. encomendo_store_fn gets nothing: the client
-- views never read the style or the hero (ADR 0036).

-- +goose Up
ALTER TABLE storefronts
    ADD COLUMN presentation_key text CHECK (presentation_key ~ '^[a-z][a-z0-9_]{1,62}$'),
    ADD COLUMN hero_title text CHECK (char_length(hero_title) BETWEEN 1 AND 60 AND hero_title !~ '[\x01-\x1f\x7f-\x9f\u2028\u2029]'),
    ADD COLUMN hero_text text CHECK (char_length(hero_text) BETWEEN 1 AND 160 AND hero_text !~ '[\x01-\x1f\x7f-\x9f\u2028\u2029]'),
    ADD COLUMN hero_cta text CHECK (hero_cta IN ('kits', 'build', 'fit')),
    ADD COLUMN cover_focal_x smallint CHECK (cover_focal_x BETWEEN 0 AND 100),
    ADD COLUMN cover_focal_y smallint CHECK (cover_focal_y BETWEEN 0 AND 100),
    ADD CONSTRAINT storefronts_cover_focal_pair CHECK ((cover_focal_x IS NULL) = (cover_focal_y IS NULL));

GRANT UPDATE (presentation_key, hero_title, hero_text, hero_cta, cover_focal_x, cover_focal_y)
    ON storefronts TO encomendo_app;

-- +goose Down
-- Dropping the columns drops their checks and their column grants.
ALTER TABLE storefronts
    DROP CONSTRAINT storefronts_cover_focal_pair,
    DROP COLUMN cover_focal_y,
    DROP COLUMN cover_focal_x,
    DROP COLUMN hero_cta,
    DROP COLUMN hero_text,
    DROP COLUMN hero_title,
    DROP COLUMN presentation_key;
