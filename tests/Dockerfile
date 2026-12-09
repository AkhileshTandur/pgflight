FROM golang:1.25.5-bookworm AS build
ENV GOMAXPROCS=2 GOMEMLIMIT=256MiB
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -p 1 -o /pgflight ./cmd/pgflight
FROM python:3.12.11-slim-bookworm
RUN pip install --no-cache-dir psycopg[binary]==3.2.9
COPY --from=build /pgflight /usr/local/bin/pgflight
COPY tests /tests
COPY migrations /migrations
ENTRYPOINT ["python", "-u", "/tests/integration.py"]
