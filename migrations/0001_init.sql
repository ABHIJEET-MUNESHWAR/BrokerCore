-- BrokerCore production schema (PostgreSQL 15+).
--
-- This schema demonstrates the horizontal partitioning/sharding strategy the
-- in-memory ShardedOrderRepository models at runtime:
--   * The orders table is RANGE-partitioned by created_at (monthly), which keeps
--     hot recent partitions small and lets old partitions be detached/archived.
--   * Each monthly partition is HASH-subpartitioned by account_id, spreading a
--     single busy account's write load across sub-partitions (sharding).
--
-- Compile-time-checked queries (sqlx) target the parent table; Postgres routes
-- rows to the correct partition transparently.

CREATE TABLE IF NOT EXISTS orders (
    id                text        NOT NULL,
    client_order_id   text        NOT NULL DEFAULT '',
    account_id        text        NOT NULL,
    symbol            text        NOT NULL,
    side              smallint    NOT NULL,
    order_type        smallint    NOT NULL,
    time_in_force     smallint    NOT NULL,
    quantity          bigint      NOT NULL CHECK (quantity > 0),
    filled_quantity   bigint      NOT NULL DEFAULT 0 CHECK (filled_quantity >= 0),
    limit_price_minor bigint      NOT NULL DEFAULT 0,
    avg_price_minor   bigint      NOT NULL DEFAULT 0,
    currency          char(3)     NOT NULL DEFAULT 'USD',
    state             smallint    NOT NULL,
    venue             text        NOT NULL DEFAULT '',
    version           bigint      NOT NULL DEFAULT 1,
    reject_code       text        NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    -- The primary key must include the partition key (created_at).
    PRIMARY KEY (id, created_at),
    CONSTRAINT filled_le_qty CHECK (filled_quantity <= quantity)
) PARTITION BY RANGE (created_at);

-- Idempotency: an (account, client_order_id) is unique per partition window.
-- Enforced with a partial unique index (empty client ids are exempt).
CREATE UNIQUE INDEX IF NOT EXISTS orders_idempotency_uq
    ON orders (account_id, client_order_id, created_at)
    WHERE client_order_id <> '';

-- Read-model index for ListByAccount (newest-first pagination).
CREATE INDEX IF NOT EXISTS orders_account_created_idx
    ON orders (account_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Example monthly partition, HASH-subpartitioned by account into 4 shards.
-- A scheduler (or pg_partman) creates the next month's partitions ahead of time.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS orders_2026_07
    PARTITION OF orders
    FOR VALUES FROM ('2026-07-01') TO ('2026-08-01')
    PARTITION BY HASH (account_id);

CREATE TABLE IF NOT EXISTS orders_2026_07_s0 PARTITION OF orders_2026_07 FOR VALUES WITH (MODULUS 4, REMAINDER 0);
CREATE TABLE IF NOT EXISTS orders_2026_07_s1 PARTITION OF orders_2026_07 FOR VALUES WITH (MODULUS 4, REMAINDER 1);
CREATE TABLE IF NOT EXISTS orders_2026_07_s2 PARTITION OF orders_2026_07 FOR VALUES WITH (MODULUS 4, REMAINDER 2);
CREATE TABLE IF NOT EXISTS orders_2026_07_s3 PARTITION OF orders_2026_07 FOR VALUES WITH (MODULUS 4, REMAINDER 3);

-- Transactional outbox for reliable event publishing (event-driven integration
-- with ClearLedger/RegGate). Rows are written in the same tx as the state change
-- and drained by a relay to the message bus (at-least-once delivery).
CREATE TABLE IF NOT EXISTS order_events_outbox (
    seq         bigserial   PRIMARY KEY,
    event_type  text        NOT NULL,
    order_id    text        NOT NULL,
    account_id  text        NOT NULL,
    payload     jsonb       NOT NULL,
    published   boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS outbox_unpublished_idx
    ON order_events_outbox (seq) WHERE published = false;
