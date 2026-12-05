# buylist

[![ci](https://github.com/ponkotuy/buylist/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/ponkotuy/buylist/actions/workflows/ci.yml?query=branch%3Amaster)

ユーザごとに管理する、シンプルな買い物リストの Web アプリです。

## 起動方法

Go 1.26 以降が必要です（依存ライブラリの要件）。cgo は不要です。

### 開発環境で動かす
開発に使う Go のバージョンは `mise.toml` で 1.27.4 に固定しています。[mise](https://mise.jdx.dev/) を入れた状態で、リポジトリのディレクトリで次を実行します。

```sh
# mise.toml に書かれた Go を入れる（最初の一度だけ）
mise install

# 起動する（依存ライブラリは初回に自動で取得される）
go run .
```

シェルで mise を有効化（`mise activate`）していない場合は、`mise exec -- go run .` で起動できます。

起動したら http://localhost:8080/ を開き、「New here? Sign up」からアカウントを作ります。データはカレントディレクトリの `buylist.db` に保存されます。

### ビルドしてから起動する
```sh
go build -o buylist .
./buylist -addr :8080 -db buylist.db
```

### オプション
| フラグ | デフォルト | 説明 |
|---|---|---|
| `-addr` | `:8080` | 待ち受けるアドレス |
| `-db` | `buylist.db` | SQLite ファイルのパス（ファイルがなければ起動時に作る） |
| `-secure` | `false` | Cookie に `Secure` 属性を付ける。HTTPS で運用するとき（リバースプロキシの裏で動かすときなど）に指定する |
| `-backup` | `false` | サーバを起動せず、DB のスナップショットを標準出力に書き出して終了する。稼働中でも使える |

### Docker で起動する（本番運用）
master に push されてテストが通ると、GitHub Actions がイメージをビルドして GitHub Container Registry に置きます（タグは `latest` とコミットの SHA）。

本番では `docker-compose.yml` を置いたディレクトリで、次のように起動します。
```sh
docker compose pull
docker compose up -d
```
- 新しいイメージに更新するときも、同じ2つのコマンドを実行します
- 設定は `docker-compose.yml` と同じディレクトリの `.env` で変えられます

  | 変数 | 既定値 | 説明 |
  |---|---|---|
  | `PORT` | `8080` | ホスト側で公開するポート番号 |
  | `COOKIE_SECURE` | `false` | `true` で Cookie に `Secure` 属性を付ける。HTTPS のリバースプロキシの裏で動かすときに指定する |

  ```
  PORT=3000
  COOKIE_SECURE=true
  ```
- コンテナはルートファイルシステムを読み取り専用にし、capability をすべて外して動かします

OS の起動時に自動で立ち上げるには、`buylist.service` を systemd に登録します。`WorkingDirectory` は `docker-compose.yml` を置いたディレクトリ（既定は `/opt/buylist`）に合わせて書き換えてください。
```sh
sudo cp buylist.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now buylist
```

DB をバックアップするには、`docker-compose.yml` を置いたディレクトリで `backup.sh` を実行します。稼働中でも一貫したスナップショットを取り、zstd で圧縮して `./backups/buylist-YYYYmmdd-HHMMSS.db.zst` に保存します（引数で保存先を変えられます）。
```sh
./backup.sh
```

1日1回自動でバックアップするには、`buylist-backup.service` と `buylist-backup.timer` を systemd に登録します。`WorkingDirectory` と `ExecStart` のパスは `buylist.service` と同じく実際の配置に合わせて書き換えてください。古いバックアップは自動では消えないので、必要に応じて整理してください。
```sh
sudo cp buylist-backup.service buylist-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now buylist-backup.timer
```

### テスト
```sh
go test ./...
```

## ファイル構成
```
main.go            起動、ルーティング、ハンドラ
db.go              SQLite のスキーマとクエリ
auth.go            パスワードのハッシュ化、セッション、認証ミドルウェア
templates/
  login.html       ログインと新規登録の画面
  index.html       メイン画面（CSS と、ドラッグ＆ドロップの JS をインラインで含む）
main_test.go       HTTP レベルの結合テスト
```
