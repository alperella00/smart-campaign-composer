-- Kabul edilen mesajlar. Aynı anahtar ikinci kez kabul edilemez.
CREATE TABLE accepted (
    idempotency_key text PRIMARY KEY,
    id              bigint GENERATED ALWAYS AS IDENTITY,
    accepted_at     timestamptz NOT NULL
);

-- Reddedilenler dahil gelen her istek.
CREATE TABLE requests (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    idempotency_key text NOT NULL,
    channel         text NOT NULL CHECK (channel IN ('sms', 'email')),
    content_hash    text NOT NULL,  -- kanal, alıcı ve metnin özeti; kendileri saklanmaz
    arrived_at      timestamptz NOT NULL,
    status          integer,        -- boşsa bağlantı cevap verilmeden koparıldı
    scope           text CHECK (scope IN ('message', 'account')),
    retry_after     text            -- istemciye gönderildiği haliyle
);

CREATE INDEX requests_by_key ON requests (idempotency_key, id);
