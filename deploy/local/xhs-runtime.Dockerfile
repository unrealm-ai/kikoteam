FROM golang:1.27.2-bookworm AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
COPY contracts /src/contracts
COPY shared/localcodex /src/shared/localcodex
COPY shared/trigger /src/shared/trigger
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/xhs-runtime ./cmd/xhs-runtime

FROM alpine:3.23
RUN apk add --no-cache ca-certificates docker-cli
COPY --from=build /out/xhs-runtime /app/xhs-runtime
ENTRYPOINT ["/app/xhs-runtime"]
