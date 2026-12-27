-- Üretim kilidi (Karar 5, 8): Claude çalışırken kampanya değişmez ve onaylanmaz.
ALTER TABLE campaigns
    ADD COLUMN generation_no    integer NOT NULL DEFAULT 0, -- her üretimde artar, kilidin kimde olduğunu söyler
    ADD COLUMN generating_until timestamptz;                -- boşsa veya geçmişse kilit açıktır
