# buylist

ユーザごとに管理する、シンプルな買い物リストの Web アプリです。

## プロダクトの方向性

### アイテムの状態は2つだけ
- **To buy**（買う）: 今、買う必要がある
- **In stock**（在庫あり）: 今は買わなくてよい（いずれ足りなくなれば To buy に戻す）

この2つ以外の状態（購入済み、保留など）は作りません。日用品のように「切れたら買う、買ったら在庫に戻す」を繰り返すものを管理するためのアプリです。

### 操作はドラッグ＆ドロップが中心
- 追加だけは入力フォームで行う（追加すると To buy に入る）
- 状態を変えるときは、アイテムをもう一方のエリア（To buy ⇔ In stock）へドラッグする
- 削除するときは、アイテムを右下のゴミ箱（Trash）へドラッグする
- 画面は2x2に分割する。上段の2マス分を To buy（アイテムは2列で並べる）、左下を In stock、右下をゴミ箱にする。どのアイテムからもゴミ箱までの距離が近くなるようにするため
- スマホのタッチ操作にも対応する（タッチではアイテム左端の ≡ をつかんでドラッグ。それ以外の場所はスクロールに使う）

### ユーザ
- Web 画面からサインアップし、ユーザ名とパスワードでログインする
- リストはユーザごとに独立していて、他のユーザとは共有しない

### 速く表示するための方針
- Go の単一バイナリで、サーバ側でレンダリングした HTML を返す
- CSS と JS は HTML にインラインで埋め込み、表示に必要なリクエストを HTML 1本だけにする
- フロントエンドのフレームワークやビルド工程は使わない
- 外部依存は `modernc.org/sqlite` と `golang.org/x/crypto/bcrypt` だけにする

## 起動方法

Go 1.26 以降が必要です（依存ライブラリの要件）。cgo は不要です。
開発に使う Go のバージョンは `mise.toml` で 1.27.4 に固定しています。[mise](https://mise.jdx.dev/) を使う場合は、最初に一度 `mise install` を実行してください。

```sh
# そのまま起動する
go run .

# ビルドしてから起動する
go build -o buylist .
./buylist -addr :8080 -db buylist.db
```

起動したら http://localhost:8080/ を開き、「New here? Sign up」からアカウントを作ります。

### オプション
| フラグ | デフォルト | 説明 |
|---|---|---|
| `-addr` | `:8080` | 待ち受けるアドレス |
| `-db` | `buylist.db` | SQLite ファイルのパス（ファイルがなければ起動時に作る） |
| `-secure` | `false` | Cookie に `Secure` 属性を付ける。HTTPS で運用するとき（リバースプロキシの裏で動かすときなど）に指定する |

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

自分でビルドして動かす場合は次のようにします。
```sh
docker build -t buylist .
docker run -d -p 8080:8080 -v buylist-data:/data buylist
```

- イメージは `distroless/static`（シェルなし）にバイナリ1つだけを置いた構成で、nonroot ユーザ（uid 65532）で動きます
- データは `/data/buylist.db` に保存されます。ボリュームを付けないと、コンテナを作り直したときに消えます
- ホストのディレクトリをバインドマウントする場合は、uid 65532 が書き込めるようにしてください
- ビルドに使う Go のバージョンは `Dockerfile` の `FROM golang:...` で指定しています。`mise.toml` を変えたときは一緒に直してください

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
