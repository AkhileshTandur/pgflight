CREATE FUNCTION pgflight_lock_waits()
RETURNS TABLE(pid integer, relation_name text, mode text, wait_seconds double precision, blockers integer[])
AS 'MODULE_PATHNAME', 'pgflight_lock_waits'
LANGUAGE C VOLATILE PARALLEL UNSAFE;
REVOKE ALL ON FUNCTION pgflight_lock_waits() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pgflight_lock_waits() TO pg_monitor;
