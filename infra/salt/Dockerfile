FROM python:3.11.13-slim-bookworm
RUN pip install --no-cache-dir salt==3007.5 looseversion==1.3.0 packaging==25.0 jinja2==3.1.6 msgpack==1.1.0 PyYAML==6.0.2 requests==2.32.4 distro==1.9.0 psutil==7.0.0
RUN pip install --no-cache-dir tornado==6.5.1 pyzmq==26.4.0 cryptography==45.0.4 python-dateutil==2.9.0.post0
ENTRYPOINT ["salt-call", "--local", "--file-root=/work/infra/salt", "--retcode-passthrough"]
