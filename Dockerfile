FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY internal/guest ./internal/guest
COPY internal/labnet ./internal/labnet
COPY web ./web
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ctf . && mkdir /data

FROM scratch
COPY --from=build /ctf /ctf
COPY --from=build --chown=65532:65532 /data /data
COPY --from=build --chown=65532:65532 /data /media
COPY --from=build --chown=65532:65532 /data /board
USER 65532:65532
ENV CTF_LISTEN=:8080 CTF_DATA=/data
EXPOSE 8080
ENTRYPOINT ["/ctf"]
