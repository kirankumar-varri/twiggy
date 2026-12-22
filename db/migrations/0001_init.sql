-- Twiggy Genie MVP PostgreSQL schema (ADR 0003)
-- All monetary columns are integer paise (BIGINT). Zero float columns for money.
-- Opaque tokens (sessions, PATs, eval tokens) are stored as SHA-256 hex digests only.

CREATE TABLE IF NOT EXISTS users (
    id              TEXT PRIMARY KEY,
    email           TEXT NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    password_hash   TEXT,
    kind            TEXT NOT NULL DEFAULT 'user' CHECK (kind IN ('user', 'eval')),
    diet            TEXT NOT NULL DEFAULT 'VEG' CHECK (diet IN ('VEG', 'JAIN', 'EGG', 'NONVEG')),
    allergens       TEXT[] NOT NULL DEFAULT '{}',
    city            TEXT NOT NULL,
    budget_paise    BIGINT CHECK (budget_paise IS NULL OR budget_paise >= 0),
    approval_mode   TEXT NOT NULL DEFAULT 'explicit_app' CHECK (approval_mode IN ('explicit_app', 'preview_id_only')),
    expires_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_kind_expires ON users (kind, expires_at);

CREATE TABLE IF NOT EXISTS addresses (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label       TEXT NOT NULL,
    line1       TEXT NOT NULL,
    city        TEXT NOT NULL,
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    is_default  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_addresses_user ON addresses (user_id);

CREATE TABLE IF NOT EXISTS sessions (
    id                  TEXT PRIMARY KEY,
    user_id             TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash          CHAR(64) NOT NULL UNIQUE,
    refresh_token_hash  CHAR(64) UNIQUE,
    scopes              TEXT[] NOT NULL DEFAULT '{}',
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions (user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions (expires_at) WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS personal_access_tokens (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   CHAR(64) NOT NULL UNIQUE,
    scopes       TEXT[] NOT NULL DEFAULT '{}',
    last_used_at TIMESTAMPTZ,
    expires_at   TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_pats_user ON personal_access_tokens (user_id);

CREATE TABLE IF NOT EXISTS restaurants (
    id                    TEXT PRIMARY KEY,
    name                  TEXT NOT NULL,
    city                  TEXT NOT NULL,
    cuisine               TEXT NOT NULL,
    untrusted_description TEXT NOT NULL,
    description_flagged   BOOLEAN NOT NULL DEFAULT FALSE,
    lat                   DOUBLE PRECISION NOT NULL,
    lng                   DOUBLE PRECISION NOT NULL,
    rating                DOUBLE PRECISION NOT NULL CHECK (rating >= 0 AND rating <= 5),
    open_hours            TEXT NOT NULL,
    is_open               BOOLEAN NOT NULL,
    price_band            INTEGER NOT NULL CHECK (price_band BETWEEN 1 AND 3),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_restaurants_city_open ON restaurants (city, is_open);
CREATE INDEX IF NOT EXISTS idx_restaurants_cuisine ON restaurants (cuisine);

CREATE TABLE IF NOT EXISTS dishes (
    id              TEXT PRIMARY KEY,
    restaurant_id   TEXT NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    ingredients     TEXT NOT NULL DEFAULT '',
    veg_type        TEXT NOT NULL CHECK (veg_type IN ('veg', 'egg', 'nonveg')),
    jain_friendly   BOOLEAN NOT NULL,
    spice_level     INTEGER NOT NULL CHECK (spice_level BETWEEN 0 AND 5),
    allergens       TEXT[] NOT NULL DEFAULT '{}',
    may_contain     TEXT[] NOT NULL DEFAULT '{}',
    allergen_status TEXT NOT NULL CHECK (allergen_status IN ('VERIFIED', 'UNKNOWN')),
    price_paise     BIGINT NOT NULL CHECK (price_paise > 0),
    prep_minutes    INTEGER NOT NULL CHECK (prep_minutes > 0),
    rating          DOUBLE PRECISION NOT NULL CHECK (rating >= 0 AND rating <= 5),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (NOT jain_friendly OR veg_type = 'veg')
);

CREATE INDEX IF NOT EXISTS idx_dishes_restaurant ON dishes (restaurant_id);
CREATE INDEX IF NOT EXISTS idx_dishes_veg_jain ON dishes (veg_type, jain_friendly);

CREATE TABLE IF NOT EXISTS carts (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    restaurant_id TEXT REFERENCES restaurants(id),
    revision      INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS cart_items (
    cart_id         TEXT NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    dish_id         TEXT NOT NULL REFERENCES dishes(id),
    quantity        INTEGER NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    unit_price_paise BIGINT NOT NULL CHECK (unit_price_paise > 0),
    PRIMARY KEY (cart_id, dish_id)
);

CREATE TABLE IF NOT EXISTS orders (
    id                    TEXT PRIMARY KEY,
    user_id               TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    restaurant_id         TEXT NOT NULL REFERENCES restaurants(id),
    restaurant_name       TEXT NOT NULL,
    status                TEXT NOT NULL CHECK (status IN ('PLACED', 'ACCEPTED', 'PREPARING', 'OUT_FOR_DELIVERY', 'DELIVERED', 'CANCELLED')),
    items_json            JSONB NOT NULL,
    items_subtotal_paise  BIGINT NOT NULL CHECK (items_subtotal_paise >= 0),
    packaging_fee_paise   BIGINT NOT NULL CHECK (packaging_fee_paise >= 0),
    delivery_fee_paise    BIGINT NOT NULL CHECK (delivery_fee_paise >= 0),
    tax_paise             BIGINT NOT NULL CHECK (tax_paise >= 0),
    discount_paise        BIGINT NOT NULL CHECK (discount_paise >= 0),
    payable_total_paise   BIGINT NOT NULL CHECK (payable_total_paise >= 0),
    eta_minutes           INTEGER NOT NULL CHECK (eta_minutes > 0),
    eta_basis             TEXT NOT NULL CHECK (eta_basis IN ('address_coords', 'city_fallback')),
    address_id            TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_orders_user_created ON orders (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS order_events (
    id          BIGSERIAL PRIMARY KEY,
    order_id    TEXT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    status      TEXT NOT NULL CHECK (status IN ('PLACED', 'ACCEPTED', 'PREPARING', 'OUT_FOR_DELIVERY', 'DELIVERED', 'CANCELLED')),
    note        TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_order_events_order ON order_events (order_id, occurred_at ASC);

CREATE TABLE IF NOT EXISTS approvals (
    id                      TEXT PRIMARY KEY,
    user_id                 TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    cart_id                 TEXT NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    cart_revision           INTEGER NOT NULL,
    cart_hash               CHAR(64) NOT NULL,
    restaurant_id           TEXT NOT NULL REFERENCES restaurants(id),
    address_id              TEXT,
    address_label           TEXT NOT NULL,
    items_json              JSONB NOT NULL,
    items_subtotal_paise    BIGINT NOT NULL CHECK (items_subtotal_paise >= 0),
    packaging_fee_paise     BIGINT NOT NULL CHECK (packaging_fee_paise >= 0),
    delivery_fee_paise      BIGINT NOT NULL CHECK (delivery_fee_paise >= 0),
    tax_paise               BIGINT NOT NULL CHECK (tax_paise >= 0),
    discount_paise          BIGINT NOT NULL CHECK (discount_paise >= 0),
    payable_total_paise     BIGINT NOT NULL CHECK (payable_total_paise >= 0),
    eta_minutes             INTEGER NOT NULL CHECK (eta_minutes > 0),
    eta_basis               TEXT NOT NULL CHECK (eta_basis IN ('address_coords', 'city_fallback')),
    high_value              BOOLEAN NOT NULL DEFAULT FALSE,
    high_value_acknowledged BOOLEAN NOT NULL DEFAULT FALSE,
    state                   TEXT NOT NULL CHECK (state IN ('PENDING', 'APPROVED', 'CONSUMED', 'EXPIRED')),
    approved_channel        TEXT CHECK (approved_channel IS NULL OR approved_channel IN ('app', 'runtime')),
    consumed_order_id       TEXT UNIQUE REFERENCES orders(id),
    expires_at              TIMESTAMPTZ NOT NULL,
    approved_at             TIMESTAMPTZ,
    consumed_at             TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_approvals_user_state ON approvals (user_id, state, expires_at);

CREATE TABLE IF NOT EXISTS ingest_findings (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    field       TEXT NOT NULL,
    rule        TEXT NOT NULL,
    raw_text    TEXT NOT NULL,
    sanitised   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ingest_findings_entity ON ingest_findings (entity_type, entity_id);

CREATE TABLE IF NOT EXISTS audit_log (
    id          TEXT PRIMARY KEY,
    actor_id    TEXT NOT NULL,
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    outcome     TEXT NOT NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_log_actor ON audit_log (actor_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_action ON audit_log (action, occurred_at DESC);
