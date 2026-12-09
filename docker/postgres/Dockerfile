FROM postgres:17.7-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends build-essential postgresql-server-dev-17 python3-venv curl && rm -rf /var/lib/apt/lists/*
RUN python3 -m venv /opt/patroni && /opt/patroni/bin/pip install --no-cache-dir 'patroni[etcd3]==4.0.6' 'psycopg2-binary==2.9.10'
COPY extension /tmp/pgflight
RUN make -C /tmp/pgflight && make -C /tmp/pgflight install && rm -rf /tmp/pgflight
COPY docker/postgres/patroni.yml /etc/patroni.yml
COPY docker/postgres/start.sh /usr/local/bin/start-patroni
RUN chmod +x /usr/local/bin/start-patroni && mkdir -p /var/lib/postgresql/patroni && chown postgres:postgres /var/lib/postgresql/patroni
ENTRYPOINT ["start-patroni"]
