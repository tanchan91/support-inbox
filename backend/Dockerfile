# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Migrations are embedded in the binary, so the migrations folder does not need copying.
# One image holds all the processes; compose picks one with the entrypoint.
RUN go build -trimpath -o /out/ ./cmd/...

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
COPY --from=build /out/intake /intake
COPY --from=build /out/worker /worker
COPY --from=build /out/sender /sender
COPY --from=build /out/assistant /assistant
EXPOSE 8080
ENTRYPOINT ["/api"]
