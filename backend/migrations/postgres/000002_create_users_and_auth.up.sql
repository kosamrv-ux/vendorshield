-- Migration: 000002 Create users table for authentication

CREATE TABLE users (
  id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  email           TEXT        NOT NULL,
  password_hash   TEXT        NOT NULL,  -- bcrypt cost 12
  role            TEXT        NOT NULL DEFAULT 'analyst',
  is_active       BOOLEAN     NOT NULL DEFAULT TRUE,
  last_login_at   TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT users_email_unique UNIQUE (email),
  CONSTRAINT users_email_nonempty CHECK (char_length(email) > 0),
  CONSTRAINT users_role_valid CHECK (role IN ('admin', 'analyst', 'viewer'))
);

CREATE INDEX idx_users_email ON users (email);
CREATE INDEX idx_users_is_active ON users (is_active) WHERE is_active = TRUE;

-- Seed a default admin user for initial setup.
-- Password: VendorShield2025! — MUST be changed immediately after first login.
-- Hash generated with: htpasswd -nbBC 12 "" VendorShield2025! | tr -d ':\n' | sed 's/$apr1/$2y/'
INSERT INTO users (email, password_hash, role)
VALUES (
  'admin@vendorshield.local',
  '$2a$12$placeholder_change_this_before_production_use_only_xxxx',
  'admin'
);

COMMENT ON TABLE users IS 'VendorShield portal users with role-based access';
COMMENT ON COLUMN users.password_hash IS 'bcrypt hash, cost factor 12; never store plaintext';
COMMENT ON COLUMN users.role IS 'admin: full access | analyst: read+write | viewer: read-only';
