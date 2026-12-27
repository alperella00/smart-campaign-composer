-- Bilinen şehirler. Listede olmayan şehirle kullanıcı kaydedilemez.
CREATE TABLE cities (
    name text PRIMARY KEY
);

CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    first_name    text CHECK (btrim(first_name) <> ''), -- bilinmiyorsa NULL
    email         text NOT NULL UNIQUE CHECK (btrim(email) <> ''),
    phone         text NOT NULL UNIQUE CHECK (btrim(phone) <> ''),
    city          text NOT NULL REFERENCES cities (name),
    birth_date    date,
    gender        text CHECK (gender IN ('female', 'male')),
    sms_consent   boolean NOT NULL,
    email_consent boolean NOT NULL
);

CREATE TABLE user_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users (id),
    event_type  text NOT NULL CHECK (event_type IN ('cart_add', 'purchase')),
    occurred_at timestamptz NOT NULL
);

-- "Bu kişi son N günde kaç kez aldı?" sorusu için.
CREATE INDEX user_events_by_user ON user_events (user_id, event_type, occurred_at);
