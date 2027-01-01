# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Migration đã được nhúng vào binary, không cần copy thư mục migrations.
# Một image chứa cả ba tiến trình; compose chọn tiến trình bằng entrypoint.
RUN go build -trimpath -o /out/ ./cmd/...

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
COPY --from=build /out/intake /intake
COPY --from=build /out/worker /worker
EXPOSE 8080
ENTRYPOINT ["/api"]
