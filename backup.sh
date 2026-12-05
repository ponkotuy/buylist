#!/bin/bash
# docker compose で動いている buylist の SQLite を丸ごとバックアップし、zstd で圧縮する。
# docker-compose.yml を置いたディレクトリで実行する。
# 使い方: ./backup.sh [出力先ディレクトリ]   （既定は ./backups）
set -euo pipefail

OUT_DIR="${1:-./backups}"
OUT="$OUT_DIR/buylist-$(date +%Y%m%d-%H%M%S).db.zst"

mkdir -p "$OUT_DIR"
# 途中で失敗したら中途半端なファイルを残さない
trap 'rm -f "$OUT"' ERR

# -backup は稼働中でも一貫したスナップショット（VACUUM INTO）を標準出力に書き出す
docker compose exec -T buylist /buylist -db /data/buylist.db -backup | zstd -q -19 -o "$OUT"

echo "$OUT"
