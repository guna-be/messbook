ALTER TABLE customers ADD COLUMN address TEXT NOT NULL DEFAULT '';

ALTER TABLE meal_logs DROP CONSTRAINT meal_logs_meal_type_check;
ALTER TABLE meal_logs ADD CONSTRAINT meal_logs_meal_type_check CHECK (meal_type IN ('breakfast','lunch','dinner'));

CREATE TABLE subscriptions (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    duration_days INT NOT NULL CHECK (duration_days > 0),
    start_date DATE NOT NULL,
    includes_breakfast BOOLEAN NOT NULL DEFAULT false,
    includes_lunch BOOLEAN NOT NULL DEFAULT false,
    includes_dinner BOOLEAN NOT NULL DEFAULT false,
    amount_paise BIGINT NOT NULL CHECK ( amount_paise >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (includes_breakfast OR includes_lunch OR includes_dinner)
);