CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    login         text        NOT NULL UNIQUE,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE balances (
    user_id   uuid          PRIMARY KEY REFERENCES users (id),
    current   numeric(15,2) NOT NULL DEFAULT 0 CHECK (current >= 0),
    withdrawn numeric(15,2) NOT NULL DEFAULT 0 CHECK (withdrawn >= 0)
);

CREATE TABLE orders (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    number      text        NOT NULL UNIQUE CHECK (number ~ '^[0-9]+$'),
    user_id     uuid        NOT NULL REFERENCES users (id),
    status      varchar(16) NOT NULL DEFAULT 'NEW'
                CHECK (status IN ('NEW', 'PROCESSING', 'INVALID', 'PROCESSED')),
    accrual     numeric(15,2) CHECK (accrual >= 0),
    uploaded_at timestamptz NOT NULL DEFAULT now(),
    checked_at  timestamptz,
    CONSTRAINT orders_accrual_only_processed CHECK (accrual IS NULL OR status = 'PROCESSED')
);

CREATE INDEX orders_user_uploaded_idx ON orders (user_id, uploaded_at DESC);

CREATE INDEX orders_pending_idx ON orders (checked_at NULLS FIRST)
    WHERE status IN ('NEW', 'PROCESSING');

CREATE TABLE withdrawals (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      uuid          NOT NULL REFERENCES users (id),
    order_number text          NOT NULL UNIQUE CHECK (order_number ~ '^[0-9]+$'),
    sum          numeric(15,2) NOT NULL CHECK (sum > 0),
    processed_at timestamptz   NOT NULL DEFAULT now()
);

CREATE INDEX withdrawals_user_processed_idx ON withdrawals (user_id, processed_at DESC);
