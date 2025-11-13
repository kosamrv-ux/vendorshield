-- Migration: 000001 Create vendors table
-- Vendors are the core entity — each row represents a monitored third-party supplier.

CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "pg_trgm";  -- for full-text search on name/slug

CREATE TABLE vendors (
  id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  name            TEXT        NOT NULL,
  slug            TEXT        NOT NULL,
  website_url     TEXT        NOT NULL,
  primary_domain  TEXT        NOT NULL,
  -- Product names used for CVE keyword matching against NVD descriptions
  product_names   TEXT[]      NOT NULL DEFAULT '{}',
  -- 1=critical (finance/auth/infra), 2=important, 3=standard
  tier            SMALLINT    NOT NULL DEFAULT 2
                  CONSTRAINT vendors_tier_range CHECK (tier BETWEEN 1 AND 3),
  tags            TEXT[]      NOT NULL DEFAULT '{}',
  notes           TEXT,
  is_active       BOOLEAN     NOT NULL DEFAULT TRUE,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT vendors_slug_unique UNIQUE (slug),
  CONSTRAINT vendors_name_nonempty CHECK (char_length(name) > 0),
  CONSTRAINT vendors_domain_nonempty CHECK (char_length(primary_domain) > 0)
);

-- Fast lookups by slug (used in URL routing)
CREATE INDEX idx_vendors_slug ON vendors (slug);

-- Filter active vendors without scanning inactive rows
CREATE INDEX idx_vendors_is_active ON vendors (is_active) WHERE is_active = TRUE;

-- DNS/SSL crawlers look up vendors by primary domain
CREATE INDEX idx_vendors_primary_domain ON vendors (primary_domain);

-- Full-text search on name and slug for the vendor list search box
CREATE INDEX idx_vendors_name_trgm ON vendors USING gin (name gin_trgm_ops);
CREATE INDEX idx_vendors_slug_trgm ON vendors USING gin (slug gin_trgm_ops);

-- Trigger to auto-update updated_at on any row modification
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER vendors_set_updated_at
  BEFORE UPDATE ON vendors
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

COMMENT ON TABLE vendors IS 'Monitored third-party vendors tracked by VendorShield';
COMMENT ON COLUMN vendors.slug IS 'URL-safe unique identifier, e.g. acme-corp';
COMMENT ON COLUMN vendors.primary_domain IS 'Root domain used by DNS and SSL crawlers, e.g. acme.com';
COMMENT ON COLUMN vendors.product_names IS 'Keywords matched against NVD CVE descriptions for CVE attribution';
COMMENT ON COLUMN vendors.tier IS '1=critical, 2=important, 3=standard — gates alert sensitivity';
