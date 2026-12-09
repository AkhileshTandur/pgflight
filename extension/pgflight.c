#include "postgres.h"
#include "fmgr.h"
#include "funcapi.h"
#include "executor/spi.h"
#include "utils/builtins.h"
#include "utils/tuplestore.h"

PG_MODULE_MAGIC;
PG_FUNCTION_INFO_V1(pgflight_lock_waits);

Datum
pgflight_lock_waits(PG_FUNCTION_ARGS)
{
    ReturnSetInfo *rsinfo = (ReturnSetInfo *) fcinfo->resultinfo;
    uint64 i;
    int rc;
    InitMaterializedSRF(fcinfo, MAT_SRF_USE_EXPECTED_DESC);
    if (SPI_connect() != SPI_OK_CONNECT)
        elog(ERROR, "pgflight: SPI connection failed");
    rc = SPI_execute(
        "SELECT l.pid, COALESCE(n.nspname || '.' || c.relname, l.locktype)::text, "
        "l.mode::text, GREATEST(0, EXTRACT(EPOCH FROM clock_timestamp() - "
        "COALESCE(l.waitstart, a.query_start)))::double precision, pg_blocking_pids(l.pid) "
        "FROM pg_catalog.pg_locks l "
        "JOIN pg_catalog.pg_stat_activity a ON a.pid=l.pid "
        "LEFT JOIN pg_catalog.pg_class c ON c.oid=l.relation "
        "LEFT JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace "
        "WHERE NOT l.granted AND a.datname=current_database() ORDER BY l.pid",
        true, 0);
    if (rc != SPI_OK_SELECT)
        elog(ERROR, "pgflight: lock query failed");
    for (i = 0; i < SPI_processed; i++) {
        Datum values[5];
        bool nulls[5];
        int j;
        for (j = 0; j < 5; j++)
            values[j] = SPI_getbinval(SPI_tuptable->vals[i], SPI_tuptable->tupdesc, j + 1, &nulls[j]);
        tuplestore_putvalues(rsinfo->setResult, rsinfo->setDesc, values, nulls);
    }
    SPI_finish();
    return (Datum) 0;
}
