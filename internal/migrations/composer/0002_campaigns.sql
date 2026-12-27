CREATE TABLE campaigns (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brief         text NOT NULL,
    rule          jsonb,                          -- kitle kuralı, belirlenene kadar NULL
    send_sms      boolean NOT NULL DEFAULT true,  -- pazarlamacının kanal seçimi
    send_email    boolean NOT NULL DEFAULT true,
    sms_body      text NOT NULL DEFAULT '',
    email_subject text NOT NULL DEFAULT '',
    email_body    text NOT NULL DEFAULT '',
    version       integer NOT NULL DEFAULT 1,     -- her değişiklikte artar
    status        text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sending', 'completed')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    approved_at   timestamptz,
    completed_at  timestamptz,
    CHECK ((status = 'draft') = (approved_at IS NULL)),
    CHECK ((status = 'completed') = (completed_at IS NOT NULL))
);

-- Kuyruk ayrı bir tablo değildir: gönderilecek iş bu satırın kendisidir (Karar 2).
CREATE TABLE messages (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- provider'a giden idempotency key
    campaign_id bigint NOT NULL REFERENCES campaigns (id),
    user_id     bigint NOT NULL REFERENCES users (id),
    channel     text NOT NULL CHECK (channel IN ('sms', 'email')),
    recipient   text NOT NULL,
    subject     text NOT NULL,  -- SMS'te boştur
    body        text NOT NULL,  -- onayda doldurulmuş metin, sonra değişmez
    status      text NOT NULL DEFAULT 'queued'
                CHECK (status IN ('queued', 'sending', 'retry_wait', 'sent', 'failed', 'unknown', 'skipped')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (campaign_id, user_id, channel) -- onay iki kez gelse de ikinci mesaj oluşamaz
);
