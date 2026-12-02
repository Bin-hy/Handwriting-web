FROM golang:1.26-alpine AS build
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/license-service ./cmd/license-service \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/handwriting-api ./cmd/handwriting-api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/ /usr/local/bin/
RUN adduser -D -H app
USER app
EXPOSE 8081 8082 9090
ENTRYPOINT ["/usr/local/bin/license-service"]
