-- Kanal başına ortak bilgi: hız sınırının sırası ve duraklama (Karar 6).
CREATE TABLE channels (
    name         text PRIMARY KEY CHECK (name IN ('sms', 'email')),
    next_slot_at timestamptz NOT NULL DEFAULT now(), -- sıradaki boş gönderim anı
    paused_until timestamptz,                        -- bu ana kadar yeni istek atılmaz
    pause_reason text,
    CHECK ((paused_until IS NULL) = (pause_reason IS NULL))
);
INSERT INTO channels (name) VALUES ('sms'), ('email');

ALTER TABLE messages
    -- Mesajın en erken alınabileceği an. queued: hemen. retry_wait: sıradaki deneme zamanı.
    -- sending: sahipliğin bittiği an; o ana kadar başka worker alamaz.
    ADD COLUMN claimable_at     timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN claim_no         integer NOT NULL DEFAULT 0, -- her alışta artar (Karar 3)
    ADD COLUMN first_claimed_at timestamptz,                -- 15 dakika buradan sayılır
    ADD COLUMN finish_reason    text CHECK (finish_reason IN ('accepted', 'rejected', 'expired', 'consent_withdrawn')),
    ADD CHECK ((status = 'queued') = (first_claimed_at IS NULL)),
    ADD CHECK ((status IN ('sent', 'failed', 'unknown', 'skipped')) = (finish_reason IS NOT NULL));

-- Alma sorgusunun sırası: önce yarım kalan işler, sonra hiç alınmamışlar. Biten mesajlar girmez.
CREATE INDEX messages_to_claim ON messages (channel, (status = 'queued'), claimable_at, id)
    WHERE status IN ('queued', 'retry_wait', 'sending');

-- Satır istekten önce açılır, cevap gelince doldurulur. outcome boşsa sonuç belirsizdir.
CREATE TABLE message_attempts (
    message_id  bigint NOT NULL REFERENCES messages (id),
    claim_no    integer NOT NULL,
    worker      text NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    outcome     text CHECK (outcome IN ('accepted', 'rejected', 'uncertain')),
    http_status integer, -- cevap hiç gelmediyse boş
    error       text,
    retry_after text,    -- provider'ın gönderdiği haliyle
    PRIMARY KEY (message_id, claim_no), -- bir alışta en fazla bir istek
    CHECK ((finished_at IS NULL) = (outcome IS NULL))
);
