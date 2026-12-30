#!/usr/bin/env bash
# Installs and operates the public server (docker-compose.prod.yml) on one Linux
# host. Steps for a new host: docs/deploy.md. After `install` it is also
# available everywhere as `auction`.
#
# How an update can be undone: players are locked out first, then the database is
# dumped, and only then do migrations run. The previous images keep the tag
# :previous. Going back restores commit, images and, if the schema may have
# changed, the dump, because old code cannot run on a newer schema.
set -Eeuo pipefail
umask 022 # the images copy file modes from the checkout

usage() {
  cat <<'TXT'
用法：sudo auction <指令>

  install            第一次安裝（可以重複執行）
  update             更新到 GitHub 上 main 的最新版，失敗時自動回到前一版
  rollback           手動回到更新前的版本
  backup             立刻備份資料庫
  restore [備份檔]   還原資料庫（不指定時列出備份讓你選）
  test-mode          查看測試模式；on 玩家名稱 加入一個帳號，off 全部關閉
  status             查看版本、服務、網站與備份狀態
TXT
}

# ------------------------------------------------------------------ helpers

LOG=/dev/null
STATE=backups/last-update
SERVICES=(server worker web tools)

# The terminal may be gone (dropped SSH connection); the work must go on.
say() {
  printf '%s\n' "$*" >>"$LOG"
  printf '%s\n' "$*" 2>/dev/null || true
}
die() { say "錯誤：$*"; exit 1; }

# quiet LABEL COMMAND...: output goes to the log and is shown only on failure.
quiet() {
  say "→ $1"
  local out code=0
  shift
  out=$(mktemp)
  "$@" >"$out" 2>&1 </dev/null || code=$?
  cat "$out" >>"$LOG"
  if [ "$code" -ne 0 ]; then
    { echo "---- 失敗，最後的輸出 ----"; tail -n 25 "$out"; echo "--------------------------"; } 2>/dev/null || true
  fi
  rm -f "$out"
  return "$code"
}

confirm() { # only "yes" counts
  local answer=
  printf '%s（輸入 yes 繼續）：' "$1"
  read -r answer || true
  [ "$answer" = yes ] || { echo "已取消，沒有做任何變更。"; exit 1; }
}

setting() { sed -n "s/^$1=//p" .env | tail -n 1; }

start_log() {
  mkdir -p backups/logs
  LOG=$PWD/backups/logs/$1-$(date +%Y%m%d-%H%M%S).log
  find backups/logs -name '*.log' -mtime +90 -delete
}

lock() { # lock SECONDS: one operation at a time
  mkdir -p backups
  chmod 700 backups # password hashes
  exec 9>backups/.lock
  flock -w "$1" 9 || die "另一個安裝、更新、備份或還原還在執行，請稍後再試。"
}

need_install() {
  [ -f .env ] && command -v docker >/dev/null || die "還沒有安裝，請先執行：sudo ./deploy.sh install"
}

# Asks Caddy on this host for the game through its real name and certificate, or
# over HTTP when another proxy (UPSTREAM_PROXY) holds the certificate.
site_ok() {
  local domain insecure=()
  domain=$(setting SITE_DOMAIN)
  if [ -n "$(setting UPSTREAM_PROXY)" ]; then
    curl -fsS --max-time 5 --noproxy "$domain" --resolve "$domain:80:127.0.0.1" \
      -o /dev/null "http://$domain/api/session" 2>>"$LOG"
    return
  fi
  [ "$domain" != localhost ] || insecure=(-k)
  curl -fsS "${insecure[@]}" --max-time 5 --noproxy "$domain" --resolve "$domain:443:127.0.0.1" \
    -o /dev/null "https://$domain/api/session" 2>>"$LOG"
}
wait_site() { # wait_site SECONDS
  local end=$((SECONDS + $1))
  until site_ok; do
    if [ "$SECONDS" -ge "$end" ]; then
      echo "這台主機上的 $(setting SITE_DOMAIN)/api/session 沒有正常回應"
      return 1
    fi
    sleep 2
  done
}

# Asks for the game the way players do, through UPSTREAM_PROXY, and says what to
# correct. Never decides whether an update worked: that proxy is not ours.
check_upstream() {
  local domain proxy answer code body seen
  domain=$(setting SITE_DOMAIN)
  proxy=$(setting UPSTREAM_PROXY)
  answer=$(curl -sS --max-time 10 --noproxy "$domain" -w '\n%{http_code}' "https://$domain/api/session" 2>>"$LOG") || true
  code=${answer##*$'\n'}
  body=${answer%$'\n'*}
  seen=$(sed -n 's/.*UPSTREAM_PROXY.* came from \([0-9a-f.:]*\)\.$/\1/p' <<<"$body")
  if [ "$code" = 200 ]; then
    say "對外：https://$domain 經過反向代理（$proxy）正常"
  elif [ -n "$seen" ]; then
    say "對外：反向代理實際上是從 $seen 連進來，但設定的是 $proxy。"
    say "      請確認 $seen 就是它，再把 $PWD/.env 的 UPSTREAM_PROXY 改成 $seen，然後執行 sudo auction install"
  elif [[ $code = 50[234] ]]; then
    say "對外：反向代理有回應，但連不到這台主機（$code）。請確認它轉送到 http、這台主機的內網 IP、80 埠。"
  elif [ "${code:-000}" = 000 ]; then
    say "對外：從這台主機連不到 https://$domain。可能是 DNS、憑證或反向代理還沒設好；"
    say "      有些路由器不能從內網連自己的對外 IP，請用手機行動網路打開網址確認。"
  else
    say "對外：https://$domain 回應 $code，請確認反向代理的設定。"
  fi
}

# ----------------------------------------------------------------- database

psql_on() { # psql_on DATABASE <SQL
  docker compose exec -T postgres sh -c \
    'exec psql -X -q -A -t -v ON_ERROR_STOP=1 -v db="$POSTGRES_DB" -U "$POSTGRES_USER" -d "${1:-$POSTGRES_DB}"' sh "$1"
}
schema_version() { # of DATABASE, "" = the game's
  psql_on "$1" <<<"SELECT max(version_id) FROM goose_db_version WHERE is_applied"
}
code_schema_version() {
  local files=(migrations/[0-9]*.sql) name
  name=$(basename "${files[-1]}")
  echo $((10#${name%%_*}))
}

DUMPED=
dump() { # dump PREFIX: sets DUMPED
  local file
  file=backups/$1-$(date +%Y%m%d-%H%M%S).dump
  # shellcheck disable=SC2016 # expanded in the container
  if ! docker compose exec -T postgres sh -c 'exec pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"' \
    </dev/null >"$file.part" 2>>"$LOG" || ! [ -s "$file.part" ]; then
    rm -f "$file.part"
    return 1
  fi
  sync "$file.part"
  mv "$file.part" "$file"
  DUMPED=$file
}

keep_newest() { # keep_newest PREFIX COUNT
  local files=("backups/$1"-*.dump) i # sorted by name, which is by time
  for ((i = 0; i < ${#files[@]} - $2; i++)); do rm -f "${files[i]}"; done
}

# Replaces the database with a dump. The dump is first restored next to it, so a
# failure leaves the current database as it was. The services must be stopped.
# load_dump FILE keep|drop: what happens to the replaced database.
load_dump() {
  if swap_in "$@"; then return 0; fi
  { echo "---- 還原失敗，最後的輸出 ----"; tail -n 8 "$LOG"; echo "------------------------------"; } 2>/dev/null || true
  psql_on postgres >/dev/null 2>&1 <<<'DROP DATABASE IF EXISTS restoring WITH (FORCE)' || true
  return 1
}
swap_in() {
  local old version
  old=replaced_$(date +%Y%m%d_%H%M%S)
  psql_on postgres >>"$LOG" 2>&1 <<<'DROP DATABASE IF EXISTS restoring WITH (FORCE); CREATE DATABASE restoring TEMPLATE template0;' || return 1
  # shellcheck disable=SC2016
  docker compose exec -T postgres sh -c \
    'exec pg_restore --exit-on-error --single-transaction --no-owner -U "$POSTGRES_USER" -d restoring' <"$1" >>"$LOG" 2>&1 || return 1
  version=$(schema_version restoring 2>>"$LOG") || return 1
  if ! [ "$version" -le "$(code_schema_version)" ]; then
    say "這個備份來自較新的版本，請先執行 sudo auction update 再還原。"
    return 1
  fi
  psql_on restoring >>"$LOG" 2>&1 <<<'ANALYZE' || return 1
  psql_on postgres >>"$LOG" 2>&1 <<SQL || return 1
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = :'db';
BEGIN;
ALTER DATABASE :"db" RENAME TO $old;
ALTER DATABASE restoring RENAME TO :"db";
COMMIT;
SQL
  if [ "$2" = drop ]; then
    psql_on postgres >>"$LOG" 2>&1 <<<"DROP DATABASE $old WITH (FORCE)" || true
  else
    say "被取代的資料庫保留在 PostgreSQL 裡，名稱是 $old。"
  fi
}

# ----------------------------------------------------------------- services

lock_players_out() { docker compose stop web server worker; }

# Runs migrations, then server and worker. Players still cannot get in.
start_backend() {
  docker compose up -d --no-build --wait --wait-timeout 180 server worker || {
    docker compose logs --no-color --tail 15 migrate server worker
    return 1
  }
  # The worker has no health check: it must survive its first seconds.
  sleep 5
  local id
  id=$(docker compose ps -q worker)
  [ -n "$id" ] && [ "$(docker inspect -f '{{.State.Status}} {{.RestartCount}}' "$id")" = "running 0" ] || {
    docker compose logs --no-color --tail 15 worker
    return 1
  }
}

# Recreated, because a changed Caddyfile or nginx file is otherwise not noticed.
let_players_in() {
  docker compose up -d --no-build --no-deps --force-recreate --wait --wait-timeout 90 web &&
    docker compose up -d --no-build --no-deps --force-recreate --wait --wait-timeout 90 caddy
}

reconcile() { docker compose run --rm --no-deps -T tools reconcile; }

tag_images() { # tag_images FROM TO
  local s
  for s in "${SERVICES[@]}"; do docker tag "auctionhouse-$s:$1" "auctionhouse-$s:$2" || return 1; done
}

# ------------------------------------------------------------------ install

install_docker() {
  local os_id codename
  # shellcheck disable=SC1091
  os_id=$(. /etc/os-release && echo "$ID")
  # shellcheck disable=SC1091
  codename=$(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
  case "$os_id" in
    ubuntu | debian) ;;
    *) die "只能在 Ubuntu 或 Debian 自動安裝 Docker。請依 https://docs.docker.com/engine/install/ 安裝後再執行一次。" ;;
  esac
  # https://docs.docker.com/engine/install/ubuntu/
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/$os_id/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  cat >/etc/apt/sources.list.d/docker.sources <<TXT
Types: deb
URIs: https://download.docker.com/linux/$os_id
Suites: $codename
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
TXT
  chmod a+r /etc/apt/sources.list.d/docker.sources
  quiet "更新套件清單" apt-get update
  quiet "安裝 Docker（約 1–3 分鐘）" env DEBIAN_FRONTEND=noninteractive apt-get install -y \
    docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  if [ -d /run/systemd/system ]; then quiet "啟動 Docker" systemctl enable --now docker; fi
}

write_env() {
  # A new password would not fit a database that already exists.
  if docker volume inspect "$(basename "$PWD" | tr '[:upper:]' '[:lower:]')_pgdata" >/dev/null 2>&1; then
    die "資料庫已經存在，但找不到 .env。請放回原本的 .env（裡面有資料庫密碼）再執行。"
  fi
  local domain=${SITE_DOMAIN:-} proxy=${UPSTREAM_PROXY:-} addresses
  if [ -z "$domain" ]; then
    printf '玩家要使用的網域（例如 game.example.com）：'
    read -r domain || true
  fi
  domain=$(printf '%s' "$domain" | tr -d '[:space:]' | tr '[:upper:]' '[:lower:]')
  domain=${domain#http://}; domain=${domain#https://}; domain=${domain%%/*}
  [[ $domain =~ ^([a-z0-9-]+\.)+[a-z0-9-]+$ || $domain = localhost ]] || die "「$domain」不是有效的網域。"
  if [ -z "${UPSTREAM_PROXY+set}" ]; then
    echo "前面有沒有另一個反向代理（例如 Nginx Proxy Manager）負責 HTTPS？"
    printf '有的話輸入它連到這台主機時使用的內網 IP，沒有就直接按 Enter：'
    read -r proxy || true
  fi
  proxy=$(printf '%s' "$proxy" | tr -d '[:space:]')
  if [ -n "$proxy" ]; then
    [[ $proxy =~ ^((25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])(\.|$)){4}$ && $proxy != *. ]] || die "「$proxy」不是有效的 IPv4 位址。"
    [[ " $(hostname -I) 127.0.0.1 " != *" $proxy "* ]] || die "$proxy 是這台主機自己的 IP，這裡要填的是反向代理的 IP。"
    # Its DNS and certificate are that proxy's business, so nothing to confirm.
    getent ahosts "$domain" >/dev/null || say "注意：現在還查不到 $domain 的 DNS，玩家要等它設定好才能進入。"
  elif [ "$domain" != localhost ]; then
    # Repeated failures make Let's Encrypt refuse the domain for a while.
    addresses=$(getent ahosts "$domain" | awk '{print $1}' | sort -u | tr '\n' ' ') || true
    [ -n "$addresses" ] || die "查不到 $domain 的 DNS。請先在網域商新增 A 紀錄指向這台主機，等幾分鐘再執行一次。"
    echo "$domain 目前指向：$addresses"
    confirm "這是這台主機對外的 IP 嗎？"
  fi
  sed -e "s/^SITE_DOMAIN=.*/SITE_DOMAIN=$domain/" \
    -e "s/^UPSTREAM_PROXY=.*/UPSTREAM_PROXY=$proxy/" \
    -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')/" \
    .env.prod.example | install -m 600 /dev/stdin .env
  say "已建立 .env（網域與隨機產生的資料庫密碼，只有 root 能讀）。"
}

install_timer() {
  [ -d /run/systemd/system ] || { say "注意：這台主機沒有 systemd，不會每天自動備份。"; return; }
  cat >/etc/systemd/system/auction-backup.service <<TXT
[Unit]
Description=Back up the Auction House database
After=docker.service

[Service]
Type=oneshot
ExecStart=$PWD/deploy.sh backup --daily
TXT
  cat >/etc/systemd/system/auction-backup.timer <<'TXT'
[Unit]
Description=Back up the Auction House database every day

[Timer]
OnCalendar=*-*-* 04:00:00 Asia/Taipei
Persistent=true

[Install]
WantedBy=timers.target
TXT
  chmod 644 /etc/systemd/system/auction-backup.{service,timer}
  quiet "設定每天凌晨 4 點（台北時間）自動備份" systemctl daemon-reload
  systemctl enable --now auction-backup.timer >>"$LOG" 2>&1
}

cmd_install() {
  lock 5
  start_log install
  [ "$(uname -s)" = Linux ] || die "只支援 Linux。"
  local memory
  memory=$(awk '/^MemTotal/ {print int($2 / 1024)}' /proc/meminfo)
  [ "$memory" -ge 1800 ] || say "注意：這台主機只有 ${memory} MB 記憶體，建置時可能不足，建議 4 GB。"
  free_space 10

  if ! docker compose version >/dev/null 2>&1; then install_docker; fi
  docker info >/dev/null 2>&1 || die "Docker 沒有在執行。請執行 sudo systemctl start docker 再試一次。"
  local compose
  compose=$(docker compose version --short)
  [ "$(printf '%s\n' 2.24.4 "${compose#v}" | sort -V | head -n 1)" = 2.24.4 ] ||
    die "Docker Compose $compose 太舊，需要 2.24.4 以上。"

  [ -f .env ] || write_env
  docker compose config -q || die ".env 的設定不完整，請看上面的訊息。"

  local domain proxy ports='( sport = :80 or sport = :443 )'
  domain=$(setting SITE_DOMAIN)
  proxy=$(setting UPSTREAM_PROXY)
  [ -z "$proxy" ] || ports='( sport = :80 )'
  if [ -z "$(docker compose ps -q caddy)" ] && [ -n "$(ss -Hltn "$ports")" ]; then
    die "80 或 443 埠已被其他程式使用。執行 sudo ss -ltnp 查看是哪一個，停用後再試一次。"
  fi
  if command -v ufw >/dev/null && [[ $(ufw status) = "Status: active"* ]]; then
    if [ -n "$proxy" ]; then
      # From anywhere: Caddy refuses everyone else, and can then tell the address
      # when UPSTREAM_PROXY is wrong.
      quiet "在主機防火牆（ufw）開放 80" ufw allow 80/tcp
    else
      quiet "在主機防火牆（ufw）開放 80 與 443" sh -c 'ufw allow 80/tcp && ufw allow 443'
    fi
  fi

  quiet "建置遊戲（第一次約 5–15 分鐘，畫面不會動是正常的）" docker compose build
  quiet "啟動資料庫、遊戲與網站" docker compose up -d --no-build --wait --wait-timeout 300
  quiet "建立物品與第一輪拍賣" docker compose run --rm -T tools seed
  quiet "核對金幣帳本" reconcile
  ln -sfn "$PWD/deploy.sh" /usr/local/bin/auction
  install_timer

  if [ -n "$proxy" ]; then
    quiet "檢查網站" wait_site 60 || die "遊戲已經啟動，但網站沒有正常回應。請把上面的訊息貼給 Claude。完整紀錄：$LOG"
    say "安裝完成，遊戲已在這台主機的 80 埠等待 $proxy 轉送：https://$domain"
    check_upstream
    return
  fi
  say "→ 等待 HTTPS 憑證（最多 2 分鐘）"
  if wait_site 120 >/dev/null; then
    say "安裝完成：https://$domain"
  else
    docker compose logs --no-color --tail 200 caddy 2>/dev/null | grep '"level":"error"' | tail -n 3 || true
    say "遊戲已經啟動，但 https://$domain 還沒有 HTTPS 憑證。"
    say "請確認網域指向這台主機，且雲端防火牆（安全群組）開放 80 與 443。"
    say "修正後 Caddy 會自動重試，再用 sudo auction status 查看，不用重新安裝。"
    exit 1
  fi
}

free_space() { # free_space GB
  local free
  free=$(df -Pk "$(docker info -f '{{.DockerRootDir}}' 2>/dev/null || echo /)" | awk 'NR == 2 {print int($4 / 1048576)}')
  [ "$free" -ge "$1" ] || die "磁碟只剩 ${free} GB，至少需要 $1 GB。"
}

# --------------------------------------------------------- update, rollback

# building -> stopped -> migrating -> open -> done; also rolled-back
PHASE='' LOST='' OLD='' NEW='' DUMP_FILE='' OLD_SCHEMA=''
save_state() {
  PHASE=$1
  printf 'OLD=%s\nNEW=%s\nDUMP_FILE=%s\nOLD_SCHEMA=%s\nPHASE=%s\n' "$OLD" "$NEW" "$DUMP_FILE" "$OLD_SCHEMA" "$PHASE" >"$STATE.new"
  sync "$STATE.new"
  mv "$STATE.new" "$STATE"
}
load_state() {
  [ -f "$STATE" ] || return 0
  # shellcheck disable=SC1090 # written by save_state
  . "./$STATE"
}

# Puts the version before the update back. Every step may be repeated, so an
# interrupted rollback can be started again.
go_back() {
  local with_database=no old_db=drop current
  LOST=''
  if [ "$PHASE" = building ]; then # the old version is still running
    git reset -q --hard "$OLD" && tag_images previous latest || return 1
    return 0 # a bare return in an EXIT trap gives the status from before the trap
  fi
  quiet "停止服務" lock_players_out || return 1
  if [ -n "$DUMP_FILE" ]; then
    # Before players were let in nothing of theirs can be lost.
    if [ "$PHASE" = migrating ]; then
      with_database=yes
    else
      current=$(schema_version "" 2>>"$LOG") || current=unknown
      [ "$current" = "$OLD_SCHEMA" ] || with_database=yes
    fi
  fi
  if [ "$with_database" = yes ] && [ "$PHASE" != migrating ]; then
    say "→ 保存目前的資料庫"
    LOST="開放玩家進入後的變動不在裡面，另存在上面的 before-rollback 備份。"
    if dump before-rollback; then say "  $DUMPED"; else old_db=keep; fi
  fi
  git reset -q --hard "$OLD" || return 1
  tag_images previous latest || return 1
  if [ "$with_database" = yes ]; then
    say "→ 還原更新前的資料庫（$DUMP_FILE）"
    load_dump "$DUMP_FILE" "$old_db" || return 1
    # From here on the database is the old one: a repeated run must not replace it.
    DUMP_FILE=
    save_state "$PHASE"
  fi
  quiet "啟動前一版" start_backend || return 1
  quiet "開放玩家進入" let_players_in || return 1
}

update_failed() {
  local code=$?
  trap - EXIT
  trap '' INT TERM
  [ "$code" -ne 0 ] || code=1
  set +e
  say "更新沒有成功，正在回到前一版……"
  if go_back; then
    save_state rolled-back
    say "已回到前一版（$(git log -1 --format='%h %s')）。資料庫：${LOST:-沒有遺失任何資料。}"
    say "請把上面的錯誤訊息貼給 Claude。完整紀錄：$LOG"
  else
    say "自動回復也失敗了，玩家現在可能無法進入。更新前的資料備份仍在 $PWD/backups。"
    say "請再執行一次 sudo auction rollback；若仍失敗，把訊息貼給 Claude。完整紀錄：$LOG"
  fi
  exit "$code"
}

cmd_update() {
  need_install
  lock 5
  start_log update
  load_state
  case "$PHASE" in
    '' | done | rolled-back) ;;
    *) die "上一次更新中途中斷。請先執行：sudo auction rollback" ;;
  esac
  [ -z "$(git status --porcelain --untracked-files=no)" ] ||
    die "主機上的程式被改過，為了不蓋掉修改而停止。用 git status 查看；設定請只改 .env。"
  free_space 5

  quiet "檢查新版本" git fetch origin main
  OLD=$(git rev-parse HEAD)
  NEW=$(git rev-parse FETCH_HEAD)
  if [ "$OLD" = "$NEW" ]; then say "已經是最新版（$(git log -1 --format='%h %s')）。"; return; fi
  git merge-base --is-ancestor "$OLD" "$NEW" || die "主機上的版本不在 main 的歷史中，無法直接更新。"
  say "這次更新包含："
  say "$(git log --first-parent --format='  %h %s' "$OLD..$NEW" | sed -n '1,15p')"

  [ -n "$(docker compose ps -q --status running postgres)" ] || die "資料庫沒有在執行。請先執行：sudo make up"
  local old_pg new_pg site_was_ok=yes books_were_ok=yes started
  old_pg=$(psql_on "" <<<"SELECT current_setting('server_version_num')::int / 10000")
  site_ok || { site_was_ok=no; say "注意：更新前網站就沒有正常回應，更新後不以此判斷成敗。"; }
  # Errors that were there before must not make every update fail.
  if ! reconcile >>"$LOG" 2>&1 </dev/null; then
    books_were_ok=no
    say "注意：更新前的帳本核對就沒有通過，更新後不以此判斷成敗。請把紀錄貼給 Claude：$LOG"
  fi
  tag_images latest previous

  # From here on every way out undoes the update. A dropped SSH connection does
  # not count: the update goes on without a terminal.
  DUMP_FILE='' OLD_SCHEMA=''
  save_state building
  trap '' HUP
  trap update_failed EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  git reset -q --hard "$NEW"
  quiet "檢查設定" docker compose config -q
  new_pg=$(docker compose config --images postgres | sed -n 's/^postgres:\([0-9]*\).*/\1/p')
  if [ "$old_pg" != "$new_pg" ]; then
    say "新版要從 PostgreSQL $old_pg 換到 $new_pg，不能自動更新，請先問 Claude。"
    exit 1
  fi
  quiet "建置新版（約 2–10 分鐘，玩家可以繼續玩）" docker compose build --pull
  # Not postgres: it is updated on purpose only (docs/deploy.md).
  quiet "下載 Caddy" docker compose pull caddy

  started=$SECONDS
  save_state stopped
  quiet "暫停遊戲" lock_players_out
  OLD_SCHEMA=$(schema_version "")
  say "→ 備份資料庫"
  dump before-update
  DUMP_FILE=$DUMPED
  say "  $DUMP_FILE"
  save_state migrating
  quiet "更新資料庫並啟動新版" start_backend
  if [ "$books_were_ok" = yes ]; then quiet "核對金幣帳本" reconcile; fi
  save_state open
  quiet "開放玩家進入" let_players_in
  if [ "$site_was_ok" = yes ]; then quiet "檢查網站" wait_site 60; fi

  trap - EXIT INT TERM
  save_state 'done'
  say "更新完成（$(git log -1 --format='%h %s')），暫停了 $((SECONDS - started)) 秒。"
  keep_newest before-update 5
  # Images of this project that no tag uses any more, and old build cache.
  docker image prune -f --filter "label=com.docker.compose.project=$(docker compose config --format json | sed -n 's/^  "name": "\(.*\)",$/\1/p')" >>"$LOG" 2>&1 || true
  docker builder prune -f --filter until=336h >>"$LOG" 2>&1 || true
}

cmd_rollback() {
  need_install
  lock 5
  start_log rollback
  load_state
  case "$PHASE" in
    '' | rolled-back) die "沒有可以回到的前一版（還沒更新過、已經回去過，或更新後還原過備份）。" ;;
  esac
  echo "將回到：$(git log -1 --format='%h %s（%cd）' --date=short "$OLD")"
  if [ "$PHASE" = "done" ]; then
    if [ -n "$DUMP_FILE" ] && [ "$(schema_version "")" != "$OLD_SCHEMA" ]; then
      [ -f "$DUMP_FILE" ] || die "找不到更新前的備份 $DUMP_FILE，無法回到前一版。"
      echo "那次更新改過資料庫結構，所以資料也會回到更新前：$(basename "$DUMP_FILE" .dump)。"
      echo "更新之後的出價、得標與新帳號都會消失（會先另外備份）。"
    else
      echo "資料庫結構沒有改變，玩家資料會保留。"
    fi
    confirm "確定要回到前一版嗎？"
  fi
  trap '' HUP
  go_back || die "沒有成功，可以再執行一次。完整紀錄：$LOG"
  save_state rolled-back
  keep_newest before-rollback 5
  say "已回到前一版。注意：再次執行 update 會重新裝上 main 的最新版。"
}

# --------------------------------------------------------- backup, restore

cmd_backup() {
  need_install
  if [ "${1:-}" = --daily ]; then
    lock 3600
    dump daily || die "備份失敗。"
    keep_newest daily 14
  else
    lock 5
    dump manual || die "備份失敗，請確認資料庫在執行：sudo auction status"
  fi
  say "備份完成：$PWD/$DUMPED（$(du -h "$DUMPED" | cut -f1)）"
}

cmd_restore() {
  need_install
  lock 5
  start_log restore
  load_state
  case "$PHASE" in
    '' | done | rolled-back) ;;
    *) die "上一次更新中途中斷。請先執行：sudo auction rollback" ;;
  esac
  local file=${1:-} files number i old_db=drop
  if [ -z "$file" ]; then
    mapfile -t files < <(find backups -maxdepth 1 -name '*.dump' -printf '%T@ %p\n' | sort -rn | cut -d' ' -f2- | head -n 20)
    [ "${#files[@]}" -gt 0 ] || die "backups 裡沒有備份。"
    for i in "${!files[@]}"; do
      printf '%3d) %s  %s\n' $((i + 1)) "$(date -r "${files[i]}" '+%Y-%m-%d %H:%M')" "$(basename "${files[i]}")"
    done
    printf '要還原哪一個？輸入編號：'
    read -r number || true
    [[ $number =~ ^[0-9]{1,2}$ ]] && ((10#$number >= 1 && 10#$number <= ${#files[@]})) || die "沒有這個編號。"
    file=${files[10#$number - 1]}
  fi
  [ -f "$file" ] || die "找不到 $file"
  echo "資料會回到這個備份的時間，之後的出價、得標與新帳號都會消失（會先備份目前的資料）。"
  confirm "確定要還原 $(basename "$file") 嗎？"

  trap '' HUP
  # Whatever happens, the game is started again.
  # shellcheck disable=SC2064
  trap "say '還原沒有成功，正在重新啟動遊戲。完整紀錄：$LOG'; { start_backend && let_players_in; } >>'$LOG' 2>&1 || say '遊戲沒有啟動，請把訊息貼給 Claude。'" EXIT
  trap 'exit 130' INT
  quiet "暫停遊戲" lock_players_out
  say "→ 備份目前的資料"
  if dump before-restore; then say "  $DUMPED"; else say "  無法備份，改為保留原資料庫。"; old_db=keep; fi
  say "→ 還原 $(basename "$file")"
  load_dump "$file" "$old_db"
  # Going back over the last update would need its dump, which no longer fits.
  if [ -n "$PHASE" ]; then save_state rolled-back; fi
  quiet "啟動遊戲" start_backend
  quiet "開放玩家進入" let_players_in
  trap - EXIT INT
  quiet "核對金幣帳本" reconcile || die "資料已還原，但帳本核對沒有通過，請把上面的訊息貼給 Claude。"
  keep_newest before-restore 5
  say "還原完成。"
}

# --------------------------------------------------------------- test mode

set_test_players() { # set_test_players IDS: writes .env and restarts the server with it
  if grep -q '^TEST_PLAYER_IDS=' .env; then
    sed -i "s/^TEST_PLAYER_IDS=.*/TEST_PLAYER_IDS=$1/" .env
  else
    printf '\n# sudo auction test-mode\nTEST_PLAYER_IDS=%s\n' "$1" >>.env
  fi
  docker compose up -d --no-build --no-deps --wait --wait-timeout 90 server
}

# The ids are looked up here, because a name that nobody has yet could be
# registered by anyone.
cmd_test-mode() {
  need_install
  lock 5
  start_log test-mode
  load_state
  case "$PHASE" in
    '' | done | rolled-back) ;;
    *) die "上一次更新中途中斷。請先執行：sudo auction rollback" ;;
  esac
  local before ids id
  before=$(setting TEST_PLAYER_IDS)
  case "${1:-}" in
    '')
      if [ -z "$before" ]; then echo "測試模式：關閉"; return; fi
      echo "測試模式：開啟，帳號如下"
      psql_on "" <<<"SELECT '  ' || name FROM users WHERE id = ANY ('{$before}'::bigint[]) ORDER BY id"
      return
      ;;
    on)
      [ $# = 2 ] && [ -n "$2" ] || die "請加上玩家名稱：sudo auction test-mode on 玩家名稱"
      id=$(psql_on "" <<<"SELECT id FROM users WHERE name = '${2//\'/\'\'}'")
      [ -n "$id" ] || die "沒有叫「$2」的玩家，請確認大小寫。"
      case ",$before," in *",$id,"*) say "「$2」已經在測試模式。"; return ;; esac
      ids=${before:+$before,}$id
      ;;
    off)
      [ $# = 1 ] || die "off 會關閉所有帳號的測試模式，後面不用加名稱。"
      if [ -z "$before" ]; then say "測試模式本來就是關閉的。"; return; fi
      ids=
      ;;
    *) die "用法：sudo auction test-mode [on 玩家名稱 | off]" ;;
  esac
  if ! quiet "重新啟動遊戲伺服器（幾秒鐘）" set_test_players "$ids"; then
    set_test_players "$before" >>"$LOG" 2>&1 </dev/null || true
    die "沒有成功，已改回原本的設定。完整紀錄：$LOG"
  fi
  if [ -n "$ids" ]; then
    say "「$2」已進入測試模式，重新整理網頁後生效。測試完執行：sudo auction test-mode off"
  else
    say "測試模式已關閉。"
  fi
}

cmd_status() {
  need_install
  local newest age
  load_state
  echo "版本：$(git log -1 --format='%h %s（%cd）' --date=short)"
  case "$PHASE" in
    '' | done | rolled-back) ;;
    *) echo "注意：上一次更新中途中斷，請執行 sudo auction rollback" ;;
  esac
  docker compose ps -a --format 'table {{.Service}}\t{{.Status}}'
  if site_ok; then echo "網站：https://$(setting SITE_DOMAIN) 正常"; else echo "網站：https://$(setting SITE_DOMAIN) 沒有正常回應"; fi
  if [ -n "$(setting UPSTREAM_PROXY)" ]; then check_upstream; fi
  [ -z "$(setting TEST_PLAYER_IDS)" ] || echo "測試模式：開啟中，查看是哪些帳號請執行 sudo auction test-mode"
  newest=$(find backups -maxdepth 1 -name '*.dump' -printf '%T@ %p\n' | sort -rn | head -n 1 | cut -d' ' -f2-)
  if [ -z "$newest" ]; then
    echo "備份：還沒有"
  else
    age=$((($(date +%s) - $(date -r "$newest" +%s)) / 3600))
    echo "備份：最新的是 $age 小時前的 $(basename "$newest")"
    [ "$age" -lt 30 ] || echo "注意：超過一天沒有備份，請查看 systemctl status auction-backup"
  fi
  df -h --output=avail,pcent / | awk 'NR == 2 {print "磁碟：剩餘 " $1 "，已使用 " $2}'
}

main() {
  export TZ=Asia/Taipei # file names and times shown
  cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")"
  local command=${1:-}
  case "$command" in
    install | update | rollback | backup | restore | test-mode | status) ;;
    *) usage; [ -z "$command" ] && exit 0 || exit 2 ;;
  esac
  [ "$(id -u)" = 0 ] || { echo "請加上 sudo 執行。"; exit 1; }
  shift
  "cmd_$command" "$@"
}

# Read completely before it runs, because update replaces this file.
main "$@"; exit
