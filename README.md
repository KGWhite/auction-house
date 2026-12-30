# Auction House（拍賣行）— Milestone 1

類似網頁遊戲 Gladiatus 拍賣行的競標系統，也是一個學習高併發設計的專案。
本里程碑的目標是 **規則正確、金幣絕不錯帳、併發下不出錯**；效能與即時性不是這個階段的目標。

- 後端：Go 1.27、PostgreSQL 19、pgx/v5 + sqlc、goose、`net/http`
- 前端：React + TypeScript + Vite、TanStack Query、Tailwind CSS（正式環境由 nginx 提供）
- 測試：testcontainers-go（真實 PostgreSQL）、`go test -race`、k6
- **全部在 Docker 內執行**：主機只需要 Docker 與 `make`，不用安裝 Go、Node、goose、sqlc、k6、C 編譯器或 PostgreSQL。

不在本里程碑範圍：Redis、訊息佇列、ORM。

## 從零啟動

先決條件：Docker（含 Compose v2）與 `make`（Debian/Ubuntu：`sudo apt install make`）。

```bash
cp .env.example .env     # 開發模式（APP_ENV=dev）；不複製就是正式模式
make up                  # 建置映像，啟動 PostgreSQL → 遷移 → server、worker、web，等到健康為止
make seed                # 44 個物品模板（32 種裝備、12 種奴隸）、第一輪拍賣；開發模式另建 6 位玩家（各 10000 金幣）
```

打開 <http://localhost:5173>，會先到登入頁。可以建立帳號登入，或在開發模式用兩個瀏覽器分頁各扮演一位同區間的玩家（例如「卡爾 23 級」與「黛安 24 級」，都在 20–29 級），
就能完整玩一輪：出價、被超越（金幣立刻退回）、結標得標、在「包裹」看到物品，再到「奴隸」為標到的奴隸穿上裝備。
種子玩家也能登入，密碼都是 `auction-dev`。

`make up` 會啟動這些容器：

| 服務 | 說明 | 埠 |
| --- | --- | --- |
| `postgres` | PostgreSQL 19，資料存在 volume `pgdata` | 5432 |
| `migrate` | 一次性：套用 goose 遷移後結束 | — |
| `server` | API（`cmd/server`） | 8080 |
| `worker` | 每 2 秒結算、依間隔刷新（`cmd/worker`） | — |
| `web` | nginx 提供建置後的前端，並把 `/api` 代理到 `server` | 5173 |

埠可在 `.env` 以 `WEB_PORT`、`API_PORT`、`POSTGRES_PORT` 修改。`make down` 停止（保留資料），`make clean` 連資料庫 volume 一起刪除。

### 從 PostgreSQL 16 升級既有資料

PostgreSQL 19 不能直接讀取 16 的資料檔。如果這個 volume 是舊版（`postgres:16`）建立的，`make up` 會停下來並提示，資料不會被更動。請執行一次：

```bash
make pg-upgrade      # 停止服務 → 備份 → 還原到 19 → 比對每張表的筆數
make up
make reconcile       # 確認金幣帳本正確
```

- 不會刪除任何東西：備份檔留在 `backups/`，舊資料檔移到 volume 內的 `16/data`。中途失敗會自動放回原位。
- 只搬移 `POSTGRES_DB` 這個資料庫；自己另外建立的資料庫仍在舊資料檔中，指令結束時會列出名稱。
- 確認無誤後可刪除舊資料檔：`docker compose run --rm --no-deps --entrypoint rm postgres -rf /var/lib/postgresql/16`
- 不需要保留資料的話，直接 `make clean` 再 `make up`、`make seed`。

### 快速試玩（縮短拍賣時間）

預設拍賣長度是 3–25 分鐘。要縮短等待，在 `.env` 設定後 `make up`（會重建並重啟服務）：

```
AUCTION_MIN_DURATION=40s
AUCTION_MAX_DURATION=90s
BAND_VERY_SHORT=15s
BAND_SHORT=30s
BAND_MEDIUM=45s
BAND_LONG=60s
SUPPLY_INTERVAL=1m
```

要立刻再刷新一輪：`POST http://localhost:8080/api/dev/refresh`（僅 `APP_ENV=dev`）。

### 正式環境

- `APP_ENV` 沒有設定時就是 `prod`：扮演玩家的標頭無效，`make seed` 也不會建立密碼公開的種子玩家。

**安裝、更新、備份與還原的逐步說明見 [docs/deploy.md](docs/deploy.md)**，都由 `deploy.sh` 完成。
需要一台 Linux 主機、一個網域，以及對外開放的 80 與 443 埠（TCP；443 另開 UDP 可使用 HTTP/3）。

- `deploy.sh install` 依 `.env.prod.example` 建立 `.env`，並以 `docker-compose.prod.yml` 多啟動一個 caddy，自動申請與更新 Let's Encrypt 憑證。
  也可以自己填好 `.env` 後執行 `make up` 與 `make seed`（Docker Compose 2.24.4 以上）。

- 前面已有 Nginx Proxy Manager 這類反向代理時，把它的內網 IP 設為 `UPSTREAM_PROXY`：憑證由它管理，caddy 改在 80 埠以 http 只接受它的連線（`docker/Caddyfile.behind-proxy`）。
- 網域的 DNS（A，有 IPv6 時加上 AAAA）要先指向主機，否則憑證申請會失敗。想先在本機試，把 `SITE_DOMAIN` 設為 `localhost`，瀏覽器會警告憑證不受信任。
- 對外只剩 80 與 443；PostgreSQL 與 API 不再開放埠，`APP_ENV` 固定為 `prod`。
- `POSTGRES_PASSWORD` 只在第一次建立資料庫時生效，已有資料時要在資料庫內自行更改。
- 忘記密碼：確認是本人後執行 `make reset-password NAME=玩家名稱`，把印出的新密碼交給對方，並請對方登入後自行更改。
- 使用自己的反向代理而不用 Caddy 時：`web` 只能讓該代理連到，並掛載 `docker/nginx-behind-proxy.conf`（否則所有玩家會被當成同一個 IP 而一起被限流）。
  代理要保留 `Host`、把客戶端位址放在 `X-Forwarded-For` 的最後一個，不可緩衝 `/api/events`，閒置逾時要大於 15 秒。
- `DATABASE_URL` 必須直接連到 PostgreSQL，或經由 session 模式的連線池：LISTEN 在 transaction 模式的 PgBouncer 下無法運作。

## 設定（環境變數）

完整清單見 [.env.example](.env.example)，compose 會自動讀取 `.env`，每個值都有預設。重點：

| 變數 | 預設 | 說明 |
| --- | --- | --- |
| `APP_ENV` | `prod` | 只有 `dev` 才啟用 `X-Dev-User-Id`、`/api/users`、`/api/dev/*`（`.env.example` 設為 `dev`） |
| `STARTING_LEVEL` / `STARTING_GOLD` | `1` / `10000` | 新註冊玩家的等級與金幣 |
| `SUPPLY_INTERVAL` | `4h` | 每隔多久可以領一次補給（沒領不累積；新玩家也要先等一次） |
| `SUPPLY_GOLD_BASE` / `SUPPLY_GOLD_PER_LEVEL` | `500` / `100` | 每次補給 = 基本值 + 每級加給 × 等級（1 級 600、55 級 6000） |
| `LEVEL_XP_BASE` / `LEVEL_XP_PER_LEVEL` | `500` / `250` | 得標花費 1 金幣得 1 經驗；升下一級所需 = 基本值 + 每級加給 × 目前等級。最高等級由 `BRACKET_MAX` 決定（59 級） |
| `DUNGEON_GOLD_BASE` / `DUNGEON_GOLD_PER_FLOOR` | `100` / `20` | 地下城每層首次通關的金幣 = 基本值 + 每層加給 × 樓層，首領加倍 |
| `DUNGEON_LOSSES_PER_DAY` / `DUNGEON_TIME_ZONE` | `3` / `Asia/Taipei` | 每天可以輸幾次，以及在哪個時區的午夜重新計算 |
| `EXPEDITION_INTERVAL` / `EXPEDITION_MAX` | `2h` / `6` | 遠征（重打已通關樓層）每隔多久恢復一次，最多存幾次 |
| `EXPEDITION_GOLD_BASE` / `EXPEDITION_GOLD_PER_FLOOR` | `50` / `15` | 遠征打贏的金幣 = 基本值 + 每層加給 × 樓層，首領不加倍 |
| `SELL_PERCENT` | `25` | 賣出得標物品的價格，為起標價的百分比（0–99，`0` 為關閉） |
| `TEST_PLAYER_IDS` | 無 | 測試模式：這些玩家 id 的地下城失敗與遠征次數不限，並可立刻結束只有他們出過價的拍賣（主機上用 `auction test-mode` 設定） |
| `SESSION_TTL` | `720h` | 登入有效時間 |
| `RATE_LIMIT_API` | `50` | 每個 IP 每秒的請求數，可短暫累積到 200 個（以下四項設為 0 即停用） |
| `RATE_LIMIT_AUTH` | `30` | 每個 IP 每 5 分鐘的登入、註冊、改密碼嘗試次數 |
| `RATE_LIMIT_REGISTER` | `5` | 每個 IP 每小時可建立的新玩家數 |
| `LIVE_PER_IP` | `100` | 每個 IP 同時開啟的即時更新連線數 |
| `TRUSTED_PROXIES` | 無（compose 設為私有網段） | 只相信來自這些網段的 `X-Real-IP` |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | `auction` | 容器內的 `DATABASE_URL` 由這三個組成 |
| `BID_INCREMENT_PERCENT` / `BID_INCREMENT_MIN` | `5` / `10` | 最低下一口價 = 現價 + max(ceil(現價×%), 最小增額) |
| `BAND_VERY_SHORT` … `BAND_LONG` | `2m 5m 10m 20m` | 時間區間門檻 |
| `AUCTION_MIN_DURATION` / `AUCTION_MAX_DURATION` | `3m` / `25m` | 拍賣長度，均勻隨機 |
| `SETTLE_INTERVAL` / `SETTLE_BATCH_SIZE` | `2s` / `50` | 結算頻率與批次大小 |
| `REFRESH_INTERVAL` / `ITEMS_PER_BRACKET` | `5m` / `8` | 刷新頻率與每區間物品數 |
| `SLAVES_PER_BRACKET` | `2` | 每區間的物品中有幾名奴隸 |

## 常用指令

| 指令 | 說明 |
| --- | --- |
| `make up` / `make down` / `make clean` | 啟動／停止／停止並刪除資料 |
| `make ps` / `make logs` | 服務狀態／追蹤記錄 |
| `make migrate` / `make migrate-down` | 套用／回退一個遷移（`up` 已自動套用） |
| `make pg-upgrade` | 把 PostgreSQL 16 的資料 volume 升級到 19（保留舊資料與備份） |
| `make sqlc` | 由 `queries/` 重新產生 `internal/db`（sqlc 容器） |
| `make seed` | 種子資料（只補上缺少的資料） |
| `make server` / `make worker` / `make web` | 在前景執行單一服務（看記錄） |
| `make web-dev` | Vite 熱重載開發伺服器 <http://localhost:5174>（API 代理到 `server`） |
| `make test` | Go 單元 + 整合 + 併發測試（連 compose 的 PostgreSQL） |
| `make test-race` | `go test -race -count=10 ./...` |
| `make test-tc` | 同樣的測試，但改用 testcontainers-go 啟動自己的 `postgres:19`（經 Docker socket） |
| `make web-test` | 前端型別檢查與單元測試 |
| `make reconcile` | 檢查所有不變量，違反時以非零狀態結束 |
| `make reset-password NAME=玩家` | 給忘記密碼的玩家一組新的隨機密碼，並登出所有裝置 |
| `make demo-race` | 不安全出價示範，印出被打破的不變量 |
| `make k6-smoke` | 50 VU 對同一場拍賣出價 30 秒，之後自動 reconcile |

## 測試

```bash
make test           # 整合測試使用 compose 的 PostgreSQL（TEST_DATABASE_URL 指向它）
make test-race      # -race，重複 10 次
make test-tc        # testcontainers-go 預設模式：每個測試套件啟動自己的 postgres:19 容器
```

`make test` / `make test-race` 在 `go` 容器內執行；整合測試在 compose 的 PostgreSQL 上建立並刪除自己的臨時資料庫，
不會動到 `auction` 資料庫。`-race` 所需的 C 編譯器已內含在 `golang` 映像中。

每個併發測試結束都會呼叫 `CheckInvariants`。主要併發情境（`tests/`）：

- 100 個 goroutine 對同一場拍賣隨機出價，最終價格等於成功出價的最大值
- 兩位玩家在多場拍賣中交錯互相超越（沒有鎖順序時會 `deadlock detected`）
- 同一個 Idempotency-Key 並發重送 20 次，只產生一筆出價
- 3 個結算 worker 同時處理同一批已結標拍賣，沒有重複結算
- 結標瞬間持續出價：結標後沒有任何出價被接受，結算正確

GitHub Actions（`.github/workflows/ci.yml`）會在每個 PR 與 `main` 的推送上執行 `go vet`、`go test -race`（testcontainers-go 模式）、
前端建置與單元測試。

### 教學示範：不安全的出價

```bash
make demo-race
```

`cmd/demo-race` 用「讀取後再寫入、不加鎖、不用交易」實作出價，30 位玩家併發對同一場拍賣出價，
結束後印出被打破的不變量（餘額與帳本不一致、被超越者的金幣沒退、最高價不等於凍結金額…）。
它在自己建立的臨時資料庫中執行，不會動到開發資料，也不會被正式程式碼引用。

## 核心設計（為什麼金幣不會錯帳）

1. **所有餘額變動都在同一個交易內寫帳本**：`internal/wallet` 的 `Grant / Freeze / Unfreeze / Spend`
   同時更新餘額與 `gold_ledger`（只追加，資料庫觸發器禁止 UPDATE／DELETE）。
2. **出價是一個交易**：明顯過低的出價先以不加鎖的查詢擋掉，其餘的先 `SELECT … FOR UPDATE` 鎖拍賣列（同一場拍賣的出價因此被序列化），
   再依 user_id 由小到大鎖玩家列（避免兩位玩家互相超越時死結），然後插入出價、凍結新出價者、
   解凍前一位出價者、更新價格。任何一步失敗全部回滾。
3. **時間以資料庫為準**：是否結標、剩餘時間、結標時間都在 SQL 中以資料庫時鐘計算；
   Go 程式不用 `time.Now()` 做業務判斷。`end_at` 絕不回傳給前端，只回傳時間區間。
4. **冪等**：`(user_id, Idempotency-Key)` 唯一；重送回傳原結果，不會重複凍結金幣；
   同一把鍵用在不同拍賣或金額則回 422。
5. **結算可重入、可多 worker 並行**：每場拍賣在獨立交易中以 `FOR UPDATE SKIP LOCKED` 鎖定並重新確認狀態。
6. **即時更新只送已提交的狀態**：提交後以 LISTEN/NOTIFY 通知所有 server，由它們重讀資料並以 SSE 推送；漏掉通知時，定期重讀會補上。
7. **隨時可對帳**：`make reconcile` 在一致的快照中檢查 11 組不變量（餘額＝帳本、無負餘額、金幣守恆、
   進行中拍賣的凍結金額、已結算拍賣的物品與扣款、
   每筆凍結金幣都屬於某場領先中的出價、每次補給恰好入帳一次、經驗值＝得標花費、裝備只穿在奴隸的對應欄位、地下城每層與每次獲勝的遠征都只獎勵一次、只有得標的物品能賣出且低於花費）。

更多取捨見 [docs/decisions.md](docs/decisions.md)。

## 目錄

```
Dockerfile        多階段建置：server、worker、tools、web
docker-compose.yml 服務與開發工具容器（profiles: tools、dev、bench）
docker-compose.prod.yml 公開上線時加上 HTTPS（caddy）並關閉其他埠
deploy.sh         主機上的安裝、更新（手動或自動）、備份與還原（docs/deploy.md）
docker/           nginx.conf、Caddyfile、Caddyfile.behind-proxy、migrate.sh、pg-upgrade.sh
cmd/server/       API 伺服器
cmd/worker/       背景工作者（結算與刷新）
cmd/reconcile/    帳本對帳工具（共用 internal/invariants 的檢查）
cmd/demo-race/    故意不安全的出價示範（教學用）
cmd/seed/         種子資料
cmd/resetpw/      管理者重設玩家密碼
cmd/k6prep/       k6 煙霧測試的獨立資料庫準備工具
internal/auction/ 拍賣規則、出價、結算、檢視
internal/auth/    註冊、登入與伺服器端 session
internal/ratelimit/ 依 IP 限流
internal/wallet/  金幣凍結、解凍、扣款與帳本
internal/supply/  定期金幣補給
internal/notify/  以 LISTEN/NOTIFY 通知各 server 有哪些變動
internal/item/    物品模板與回合刷新
internal/gear/    奴隸穿戴裝備與攻擊、防禦、敏捷的計算
internal/dungeon/ 地下城的戰鬥、樓層、進度與獎勵
internal/invariants/ CheckInvariants（測試與 reconcile 共用）
internal/httpapi/ HTTP handler 與路由
internal/config/  環境變數設定
internal/db/      sqlc 產生的程式碼 + 連線／交易輔助
internal/testutil/ 測試資料庫與測試資料
queries/ migrations/ SQL 查詢與 goose 遷移
tests/            併發測試（出價、結算、結標瞬間）
web/              React 前端
k6/               壓測腳本
docs/             deploy.md（部署步驟）、decisions.md（設計決策）、benchmarks.md（基準數字）、high-concurrency.md（高併發評估）
```

## HTTP API 摘要

身分由登入後的 session cookie 決定。`APP_ENV=dev` 時可另以標頭 `X-Dev-User-Id` 扮演任何玩家，優先於 cookie。

| 方法與路徑 | 說明 |
| --- | --- |
| `POST /api/register` | 建立玩家並登入 `{"name": "...", "password": "..."}` |
| `POST /api/login`、`POST /api/logout` | 登入（本文同上）／登出 |
| `GET /api/session` | 目前登入的玩家（未登入時 `player` 為 null）與是否為開發模式 |
| `GET /api/users` | 玩家清單（dev） |
| `GET /api/auctions?bracket=&type=&sort=` | 拍賣列表（預設只列進行中）；`type` 可為 `slave`、`equipment`（所有裝備）或單一裝備類型 |
| `GET /api/auctions/{id}` | 單場拍賣 |
| `GET /api/events` | 即時更新（SSE）：`auctions` 給所有人，`me` 只給本人。dev 可用 `?dev_user_id=` 扮演玩家 |
| `POST /api/auctions/{id}/bids` | 出價 `{"amount": 1103}`，標頭 `Idempotency-Key` 必填 |
| `GET /api/me`、`/api/me/inbox`、`/api/me/ledger` | 玩家資料、包裹、帳本（最新在前，`limit` / `before_id` 分頁） |
| `GET /api/me/roster` | 自己的奴隸（`base` 為本身數值、`total` 為加上裝備的總和）與裝備（`slave_id` 為穿著它的奴隸） |
| `PUT /api/me/equipment/{id}` | 為奴隸穿上裝備 `{"slave_id": 12}`，`null` 為卸下；回傳與 `roster` 相同的內容，重送不會改變結果 |
| `DELETE /api/me/slaves/{id}/equipment` | 卸下一名奴隸的全部裝備；回傳與 `roster` 相同的內容，重送不會改變結果 |
| `POST /api/me/items/{id}/sale` | 賣出裝備或奴隸，回傳 `{"gold": 146}`；重送會得到相同結果，不會重複付款。賣價在 `roster` 與 `inbox` 的 `sell_price`（不能賣時為 null） |
| `GET /api/me/dungeon` | 地下城進度、下一層的敵人與獎勵、今天還能輸幾次、可出戰的奴隸；`expedition` 為遠征的剩餘次數、恢復時間與各層金幣 |
| `PUT /api/me/dungeon/team` | 記住出戰隊伍 `{"team": [12, 15, 9]}`（由前到後 1–3 名奴隸），可安全重送；回傳與 `GET /api/me/dungeon` 相同的內容 |
| `POST /api/me/dungeon/fights` | 挑戰下一層 `{"floor": 7, "team": [12, 15, 9]}`（由前到後 1–3 名奴隸），標頭 `Idempotency-Key` 必填；回傳勝負、金幣與每一擊 |
| `POST /api/me/dungeon/expeditions` | 遠征：再打一次已通關的樓層，請求與回傳格式同上；輸贏都用掉一次遠征，不影響樓層與當天的失敗次數 |
| `POST /api/me/dungeon/starter` | 領取新手奴隸（每人一次），回傳與 `GET /api/me/dungeon` 相同的內容 |
| `POST /api/me/password` | 更改密碼 `{"current_password": "...", "new_password": "..."}`，成功回 204 並換發 session，其餘 session 全部失效 |
| `POST /api/me/supply` | 領取補給，回傳 `{"amount": 600}`；時間未到回 `supply_not_ready` 409。下次金額與剩餘秒數在 `GET /api/me` 的 `supply`；升級進度在 `xp`（最高等級時 `needed` 為 null） |
| `POST /api/dev/refresh` | 立即刷新一輪（dev） |

出價錯誤：`bid_too_low` 409（附 `min_next_bid`）、`already_top_bidder` 409、`auction_ended` 410、
`insufficient_gold` / `level_bracket_mismatch` / `idempotency_key_reused` 422、`auction_not_found` 404、缺少冪等鍵 400、未登入 401。
登入與註冊錯誤：`invalid_credentials` 401、`too_many_attempts` 429、`name_taken` 409、`invalid_name` / `invalid_password` 400、`server_busy` 503；改密碼時目前密碼錯誤為 `wrong_password` 403。
穿戴裝備錯誤：`item_not_found`、`slave_not_found` 404。
賣出錯誤：`item_not_found` 404、`not_sellable`（免費的奴隸，或賣出已關閉）/ `item_worn`（奴隸正穿著）409。
地下城錯誤：`invalid_team` 400、`slave_not_found` 404、`wrong_floor` / `no_tries_left` / `floor_not_beaten` / `no_expeditions_left` / `starter_taken` 409、`idempotency_key_reused` 422。
限流：`rate_limited`、`too_many_registrations` 429，附 `Retry-After` 標頭（秒）。
錯誤格式：`{"error": {"code": "bid_too_low", "message": "...", "min_next_bid": 1103}}`。

## 基準測試

見 [docs/benchmarks.md](docs/benchmarks.md)；目前的極限與之後的擴充時機見 [docs/high-concurrency.md](docs/high-concurrency.md)。
