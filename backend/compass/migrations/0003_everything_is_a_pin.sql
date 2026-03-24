-- +goose Up
ALTER TABLE pins ADD COLUMN IF NOT EXISTS type TEXT NOT NULL DEFAULT 'location'; -- 'location', 'bookmark', 'history', 'note'
ALTER TABLE pins ADD COLUMN IF NOT EXISTS title TEXT;
ALTER TABLE pins ADD COLUMN IF NOT EXISTS url TEXT;
ALTER TABLE pins ADD COLUMN IF NOT EXISTS metadata JSONB;
ALTER TABLE pins ALTER COLUMN lat DROP NOT NULL;
ALTER TABLE pins ALTER COLUMN lng DROP NOT NULL;

-- Index for fast type-based lookups (e.g., all bookmarks)
CREATE INDEX IF NOT EXISTS idx_pins_type ON pins(type);

-- Index for URL-based lookups (prevent duplicate history/bookmarks)
CREATE INDEX IF NOT EXISTS idx_pins_url ON pins(url) WHERE url IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_pins_url;
DROP INDEX IF EXISTS idx_pins_type;
ALTER TABLE pins DROP COLUMN IF EXISTS metadata;
ALTER TABLE pins DROP COLUMN IF EXISTS url;
ALTER TABLE pins DROP COLUMN IF EXISTS title;
ALTER TABLE pins DROP COLUMN IF EXISTS type;
ALTER TABLE pins ALTER COLUMN lat SET NOT NULL;
ALTER TABLE pins ALTER COLUMN lng SET NOT NULL;
