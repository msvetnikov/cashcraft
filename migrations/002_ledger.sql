-- +goose Up
CREATE TABLE ledger_revisions (
    user_id text PRIMARY KEY,
    revision bigint NOT NULL
);

CREATE TABLE budgets (
    user_id text NOT NULL,
    category text NOT NULL CHECK (char_length(category) BETWEEN 1 AND 100),
    limit_cents bigint NOT NULL CHECK (limit_cents BETWEEN 1 AND 99999999999999),
    PRIMARY KEY (user_id, category)
);

CREATE TABLE transactions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id text NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents BETWEEN 1 AND 99999999999999),
    category text NOT NULL CHECK (char_length(category) BETWEEN 1 AND 100),
    description text NOT NULL CHECK (char_length(description) <= 1000),
    spent_on date NOT NULL
);
CREATE INDEX transactions_user_category ON transactions (user_id, category);
CREATE INDEX transactions_user_date ON transactions (user_id, spent_on, id);

-- +goose Down
DROP TABLE transactions;
DROP TABLE budgets;
DROP TABLE ledger_revisions;
