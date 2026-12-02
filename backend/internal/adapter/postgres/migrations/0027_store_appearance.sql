-- The store appearance editor (ADR 0037, Storage): theme colours, header,
-- strip, catalog price display, footer and its photo, and the hero's button
-- words and legibility.
--
-- Every new column is nullable and nothing is backfilled: a null reads as
-- today's page ("Automática" colours, today's header, no strip, the default
-- price display, no footer), so no existing store changes its look.
--
--   - theme, header, strip, catalog_display and footer are jsonb objects, as
--     info and sections are (0020): each is owned by this one row, read and
--     written whole and never queried. Their rules (lengths, targets, hex
--     colours, contrast, https links) live in domain/portal, and
--     RestoreStorefront refuses a stored value that is not in normal form.
--   - footer_key has the shape of cover_key: this store's own folder, so no
--     row can point at another store's object. The footer photo's focal
--     point lives in footer.
--   - hero_label is plain, single-line text, with the control class of 0026.
--   - hero_cta gains the section targets tracking, about and footer.
--
-- RLS: the policies of 0020 (tenant_read, staff_insert, staff_update) and
-- the store page fence of 0021 cover the whole row; the new columns hold no
-- reference to another table, so they need no policy or composite key of
-- their own. The audit trigger already records them.
--
-- Grants: encomendo_app gets UPDATE on the new columns, as on the other
-- columns staff edit. encomendo_store_fn gets nothing: the client views
-- never read the appearance.

-- +goose Up
ALTER TABLE storefronts
    ADD COLUMN theme jsonb CHECK (jsonb_typeof(theme) = 'object'),
    ADD COLUMN header jsonb CHECK (jsonb_typeof(header) = 'object'),
    ADD COLUMN strip jsonb CHECK (jsonb_typeof(strip) = 'object'),
    ADD COLUMN catalog_display jsonb CHECK (jsonb_typeof(catalog_display) = 'object'),
    ADD COLUMN footer jsonb CHECK (jsonb_typeof(footer) = 'object'),
    ADD COLUMN footer_key text CHECK (footer_key ~ ('^t/' || tenant_id || '/portal/footer/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')),
    ADD COLUMN hero_label text CHECK (char_length(hero_label) BETWEEN 1 AND 30 AND hero_label !~ '[\x01-\x1f\x7f-\x9f  ]'),
    ADD COLUMN hero_shade smallint CHECK (hero_shade BETWEEN 0 AND 80),
    ADD COLUMN hero_panel boolean NOT NULL DEFAULT false;

-- The 0026 check is the column's own, named by Postgres.
ALTER TABLE storefronts
    DROP CONSTRAINT storefronts_hero_cta_check,
    ADD CONSTRAINT storefronts_hero_cta_check CHECK (hero_cta IN ('kits', 'build', 'fit', 'tracking', 'about', 'footer'));

GRANT UPDATE (theme, header, strip, catalog_display, footer, footer_key, hero_label, hero_shade, hero_panel)
    ON storefronts TO encomendo_app;

-- +goose Down
-- A hero target added here cannot survive the old check: it reads as no
-- button, as an unavailable target already does.
UPDATE storefronts SET hero_cta = NULL WHERE hero_cta IN ('tracking', 'about', 'footer');
ALTER TABLE storefronts
    DROP CONSTRAINT storefronts_hero_cta_check,
    ADD CONSTRAINT storefronts_hero_cta_check CHECK (hero_cta IN ('kits', 'build', 'fit'));
-- Dropping the columns drops their checks and their column grants.
ALTER TABLE storefronts
    DROP COLUMN hero_panel,
    DROP COLUMN hero_shade,
    DROP COLUMN hero_label,
    DROP COLUMN footer_key,
    DROP COLUMN footer,
    DROP COLUMN catalog_display,
    DROP COLUMN strip,
    DROP COLUMN header,
    DROP COLUMN theme;
