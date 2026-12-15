FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ctf . && mkdir /data && chown 65532:65532 /data

FROM scratch
COPY --from=build /ctf /ctf
COPY --from=build --chown=65532:65532 /data /data
USER 65532:65532
ENV CTF_LISTEN=:8080 CTF_DATA=/data
EXPOSE 8080
ENTRYPOINT ["/ctf"]
