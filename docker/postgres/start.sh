#!/bin/sh
set -eu
mkdir -p /var/lib/postgresql/patroni
chown postgres:postgres /var/lib/postgresql/patroni
chmod 700 /var/lib/postgresql/patroni
export PATRONI_NAME="${PATRONI_NAME:-$(hostname)}"
export PATRONI_POSTGRESQL_CONNECT_ADDRESS="${PATRONI_POSTGRESQL_CONNECT_ADDRESS:-$(hostname -f):5432}"
export PATRONI_RESTAPI_CONNECT_ADDRESS="${PATRONI_RESTAPI_CONNECT_ADDRESS:-$(hostname -f):8008}"
exec gosu postgres /opt/patroni/bin/patroni /etc/patroni.yml
