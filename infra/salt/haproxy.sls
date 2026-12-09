/work/infra/generated/haproxy.cfg:
  file.managed:
    - source: salt://haproxy.cfg.jinja
    - template: jinja
    - makedirs: true
    - mode: '0644'
