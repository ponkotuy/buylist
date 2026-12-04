# ビルド用。Go のバージョンは mise.toml と揃えること
FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# pure Go（cgo 不要）なので静的バイナリにできる。テンプレートはバイナリに埋め込まれる
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /buylist . \
 && mkdir /data

# 実行用。シェルもパッケージマネージャもない最小イメージで、nonroot ユーザ (uid 65532) で動かす
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /buylist /buylist
# SQLite の保存先。nonroot ユーザが書き込めるようにしておく
COPY --from=build --chown=65532:65532 /data /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/buylist", "-addr", ":8080", "-db", "/data/buylist.db"]
