-- "Bu kampanyada bitmemiş mesaj kaldı mı?" her biten mesajda sorulur; bitenleri taramasın.
CREATE INDEX messages_unfinished ON messages (campaign_id)
    WHERE status IN ('queued', 'retry_wait', 'sending');
