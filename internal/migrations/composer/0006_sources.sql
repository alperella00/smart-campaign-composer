-- Kitleyi ve her metni kimin ürettiği (Karar 5): model adı, 'mock' veya 'human' (elle düzenlendi).
-- Metin yokken boştur. Bu dosyadan önce yazılmış olanların kaynağı bilinmez, onlarda da boştur.
ALTER TABLE campaigns
    ADD COLUMN rule_source  text NOT NULL DEFAULT '',
    ADD COLUMN sms_source   text NOT NULL DEFAULT '',
    ADD COLUMN email_source text NOT NULL DEFAULT '';
