-- Runs on every monitoring setup, including databases in existing Docker volumes.
SELECT 'CREATE ROLE products_monitor LOGIN'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'products_monitor')
\gexec

ALTER ROLE products_monitor WITH LOGIN PASSWORD :'monitor_password';
GRANT pg_read_all_stats TO products_monitor;
GRANT CONNECT ON DATABASE postgres TO products_monitor;
ALTER ROLE products_monitor SET default_transaction_read_only = on;
ALTER ROLE products_monitor SET statement_timeout = '1500ms';
