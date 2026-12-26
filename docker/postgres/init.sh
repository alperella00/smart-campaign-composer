#!/bin/sh
# Boş volume ile ilk açılışta bir kez çalışır.
# İki ayrı veritabanı ve iki ayrı kullanıcı kurar; birbirlerine bağlanamazlar.
set -eu

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<'SQL'
CREATE ROLE composer_app LOGIN PASSWORD 'composer_app';
CREATE ROLE mock_provider LOGIN PASSWORD 'mock_provider';

CREATE DATABASE composer OWNER composer_app;
CREATE DATABASE mock_provider OWNER mock_provider;

-- Postgres varsayılan olarak herkese bağlanma izni verir; kaldırıyoruz.
REVOKE CONNECT ON DATABASE composer FROM PUBLIC;
REVOKE CONNECT ON DATABASE mock_provider FROM PUBLIC;
SQL
