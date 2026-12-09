FROM golang:1.25.5-bookworm AS build
ENV GOMAXPROCS=2 GOMEMLIMIT=256MiB
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -p 1 -trimpath -o /pgflight ./cmd/pgflight
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /pgflight /pgflight
COPY migrations /migrations
WORKDIR /
ENTRYPOINT ["/pgflight"]
