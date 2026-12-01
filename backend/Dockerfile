# Backend image: static Go binary on a minimal runtime, running as a non-root user.

FROM golang AS build
WORKDIR /src

# Dependencies first, so this layer is reused until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO is off because a glibc-linked binary fails on musl/alpine (deployment.md).
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM alpine
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /out/api /usr/local/bin/api
USER app
EXPOSE 3100
ENTRYPOINT ["/usr/local/bin/api"]
