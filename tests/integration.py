"""Real database checks and failover worker. No simulated success results."""
import argparse
import json
import os
import pathlib
import subprocess
import threading
import time
import uuid

import psycopg

DSN = os.environ.get('DATABASE_URL')
if not DSN:
    DSN = psycopg.conninfo.make_conninfo(host=os.environ.get('PGHOST','haproxy'), user='postgres', dbname='postgres', password=os.environ['PGFLIGHT_PASSWORD'], sslmode='disable')
    os.environ['DATABASE_URL'] = DSN
REPORTS = pathlib.Path('/reports')


def connect():
    return psycopg.connect(DSN, connect_timeout=3, autocommit=True)


def wait_ready(seconds=180):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            with connect() as c:
                c.execute("SET statement_timeout='5s'")
                c.execute('CREATE EXTENSION IF NOT EXISTS pgflight')
                c.execute('CREATE TABLE IF NOT EXISTS failover_ledger (id text PRIMARY KEY, payload text NOT NULL)')
                return
        except psycopg.Error:
            time.sleep(1)
    raise RuntimeError('cluster did not become writable')


def cli(directory='/migrations', *args, ok=True):
    result = subprocess.run(['pgflight', 'up', '--dir', directory, *args], capture_output=True, text=True)
    if ok and result.returncode:
        raise AssertionError(result.stderr)
    return result


def safety():
    wait_ready()
    cli()
    cli()  # replay is a no-op
    with connect() as c:
        assert c.execute("SELECT indisvalid FROM pg_index WHERE indexrelid='accounts_email_idx'::regclass").fetchone()[0]
    directory = pathlib.Path('/tmp/blocked'); directory.mkdir(exist_ok=True)
    (directory/f'{int(time.time()*1000)}_blocked.sql').write_text('-- +goose Up\nALTER TABLE accounts ADD COLUMN safety_probe text;\n-- +goose Down\nALTER TABLE accounts DROP COLUMN safety_probe;\n')
    assert cli(str(directory), ok=False).returncode != 0
    with connect() as holder:
        holder.execute('BEGIN')
        holder.execute('SELECT * FROM accounts')  # AccessShareLock conflicts with ALTER TABLE
        started = time.monotonic()
        result = cli(str(directory), '--allow-risk', ok=False)
        assert result.returncode != 0 and 'lock timeout' in result.stderr, result.stderr
        assert time.monotonic()-started < 10
        holder.execute('ROLLBACK')
    # Exercise the compiled C function with an actual blocked backend.
    with connect() as holder, connect() as waiter, connect() as observer:
        holder.execute('BEGIN'); holder.execute('LOCK TABLE accounts IN ACCESS EXCLUSIVE MODE')
        errors = []
        def blocked():
            try:
                waiter.execute("SET statement_timeout='8s'")
                waiter.execute('SELECT * FROM accounts')
            except psycopg.Error as e:
                errors.append(str(e))
        thread = threading.Thread(target=blocked); thread.start()
        try:
            deadline=time.monotonic()+5
            rows=[]
            while time.monotonic()<deadline:
                rows=observer.execute('SELECT * FROM pgflight_lock_waits()').fetchall()
                if rows: break
                time.sleep(.1)
            assert any('accounts' in row[1] and row[4] for row in rows), rows
            result=cli(ok=False)
            assert result.returncode != 0 and 'existing lock waits' in result.stderr, result.stderr
        finally:
            holder.execute('ROLLBACK'); thread.join()
    print(json.dumps({'safety_checks': 'passed', 'checks': ['migration replay', 'valid concurrent index', 'static risk refusal', 'server lock timeout', 'C lock telemetry', 'live preflight refusal']}))


def failover(run):
    wait_ready()
    token=uuid.uuid4().hex
    table='probe_'+token
    directory=pathlib.Path('/tmp/failover'); directory.mkdir(exist_ok=True)
    version=int(time.time()*1000)
    # Transactional DDL is deliberately kept open so the orchestrator can kill
    # the primary at a verified point, rather than guessing with a sleep.
    (directory/f'{version}_probe.sql').write_text(f'-- +goose Up\nCREATE TABLE {table}(id integer PRIMARY KEY);\nSELECT pg_sleep(60);\nINSERT INTO {table} VALUES (1);\n-- +goose Down\nDROP TABLE {table};\n')
    acknowledged={}
    with connect() as c:
        old_primary=c.execute('SELECT inet_server_addr()::text').fetchone()[0]
        for i in range(100):
            key=f'{token}-{i}'; payload=uuid.uuid4().hex
            c.execute('INSERT INTO failover_ledger VALUES (%s,%s)',(key,payload))
            acknowledged[key]=payload
    stop=threading.Event()
    successes=[]
    def writer():
        i=100
        while not stop.is_set():
            try:
                with connect() as c:
                    c.execute("SET statement_timeout='3s'")
                    server=c.execute('SELECT inet_server_addr()::text').fetchone()[0]
                    while not stop.is_set():
                        key=f'{token}-{i}'; payload=uuid.uuid4().hex; i+=1
                        c.execute('INSERT INTO failover_ledger VALUES (%s,%s)',(key,payload))
                        acknowledged[key]=payload
                        successes.append((time.time(),server))
                        time.sleep(.03)
            except psycopg.Error:
                time.sleep(.1)
    thread=threading.Thread(target=writer); thread.start()
    migration=subprocess.Popen(['pgflight','up','--dir',str(directory),'--timeout','90s'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    result={'run':run,'passed':False}
    try:
        deadline=time.monotonic()+30
        active=False
        while time.monotonic()<deadline:
            with connect() as c:
                active=c.execute("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE application_name='pgflight' AND wait_event='PgSleep')").fetchone()[0]
            if active: break
            if migration.poll() is not None: raise AssertionError(migration.communicate())
            time.sleep(.2)
        assert active, 'migration never reached PgSleep'
        ready=REPORTS/f'ready-{run}.json'
        ready.write_text(json.dumps({'run':run,'token':token}))
        killed=REPORTS/f'killed-{run}.json'
        deadline=time.monotonic()+90
        while not killed.exists():
            if time.monotonic()>deadline: raise AssertionError('orchestrator did not kill primary')
            time.sleep(.1)
        event=json.loads(killed.read_text(encoding='utf-8-sig')); kill_time=event['time']
        while not any(t>kill_time and server!=old_primary for t,server in successes):
            if time.time()-kill_time>45: raise AssertionError('write recovery exceeded 45 seconds')
            time.sleep(.1)
        recovery=min(t for t,server in successes if t>kill_time and server!=old_primary)-kill_time
        assert recovery < 45, f'write recovery took {recovery:.3f}s'
        stop.set(); thread.join(timeout=10); assert not thread.is_alive()
        out,err=migration.communicate(timeout=15)
        assert migration.returncode != 0, 'interrupted migration unexpectedly succeeded'
        with connect() as c:
            actual=dict(c.execute('SELECT id,payload FROM failover_ledger WHERE id LIKE %s',(token+'-%',)).fetchall())
            missing=[k for k,v in acknowledged.items() if actual.get(k)!=v]
            assert not missing, f'{len(missing)} acknowledged rows lost or changed'
            assert c.execute('SELECT to_regclass(%s)',(table,)).fetchone()[0] is None, 'partial DDL survived'
            assert not c.execute('SELECT EXISTS(SELECT 1 FROM goose_db_version WHERE version_id=%s AND is_applied)',(version,)).fetchone()[0]
        # Resume explicitly after inspecting the failed transaction. Same version,
        # shortened fixture delay; real released migrations must remain immutable.
        path=directory/f'{version}_probe.sql'; path.write_text(path.read_text().replace('pg_sleep(60)','pg_sleep(0)'))
        cli(str(directory))
        with connect() as c:
            assert c.execute(f'SELECT count(*) FROM {table}').fetchone()[0]==1
        result.update(passed=True,recovery_seconds=round(recovery,3),acknowledged_rows=len(acknowledged),missing_rows=0,atomic_rollback=True,resume_verified=True)
    except Exception as e:
        result['error']=str(e)
        raise
    finally:
        stop.set(); thread.join(timeout=10)
        if migration.poll() is None: migration.kill(); migration.communicate()
        (REPORTS/f'run-{run}.json').write_text(json.dumps(result,indent=2))
        print(json.dumps(result))


if __name__=='__main__':
    p=argparse.ArgumentParser(); p.add_argument('mode',choices=['safety','failover']); p.add_argument('--run',type=int,default=1)
    args=p.parse_args(); REPORTS.mkdir(exist_ok=True)
    safety() if args.mode=='safety' else failover(args.run)
