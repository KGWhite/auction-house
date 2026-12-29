# 設計決策紀錄

規格未涵蓋、或實作時需要取捨的細節，都記錄於此。每項決策皆選擇「最簡單且與規格一致」的做法。

## 環境與工具

0. **全部 Docker 化**：主機只需要 Docker 與 make。`Dockerfile` 是多階段建置（`server`、`worker`、`tools`、`web`），
   `docker-compose.yml` 含執行服務（postgres、migrate、server、worker、web）與以 profile 區分的工具容器
   （`tools`：seed／reconcile／demo-race／k6prep／goose；`dev`：go、go-tc、sqlc、node；`bench`：k6）。
   Go 測試在官方 `golang` 映像中執行（內含 gcc，所以 `-race` 不需另外裝編譯器）；sqlc、k6 也都是官方映像。
   容器以 root 執行開發工具，因此由容器寫出的檔案（例如 `make sqlc`）在主機上可能是 root 擁有。
   正式執行的 server、worker、tools 映像以非 root 使用者（uid 10001）執行。
   nginx 提供建置後的前端並把 `/api` 代理到 `server`（以 Docker DNS 在請求時解析，不要求啟動順序）。
   `worker` 在尚未 seed（沒有任何物品模板）時不會建立空回合，避免白白用掉一個刷新間隔。
1. **測試資料庫來源**：整合測試預設以 testcontainers-go 啟動 `postgres:19` 容器（`make test-tc`，
   經 Docker socket，已驗證通過）。`make test` / `make test-race` 則設定 `TEST_DATABASE_URL` 指向 compose 的
   PostgreSQL，每個測試套件在其上建立專屬的臨時資料庫並於結束時刪除，速度較快。兩種模式使用同一份遷移檔與同一份測試程式。
2. **遷移檔同時被 goose CLI 與 Go 程式使用**：`migrations/embed.go` 以 `go:embed` 內嵌 SQL，
   測試與 `cmd/demo-race` 透過 goose library 套用；`make migrate` 則使用 goose CLI。
3. **新增的套件**（規格目錄未列出，但為必要）：
   - `internal/invariants`：`CheckInvariants`，供測試與 `cmd/reconcile` 共用同一份實作。
   - `internal/testutil`：測試資料庫與測試資料（fixtures），純 SQL，不依賴業務套件，避免循環引用。
   - `cmd/seed`：`make seed` 的實作。
4. **README 使用繁體中文**（規格只規定 `docs/` 下為繁中；README 面向使用者，故同樣使用繁中）。
   程式碼、註解、commit 訊息皆為英文。

## 資料庫

5. **append-only 於資料庫層強制**：`bids`、`gold_ledger` 以 `BEFORE UPDATE OR DELETE` 觸發器拒絕修改，
   而不只是約定。測試以 `TRUNCATE` 重置資料，不觸發這些列級觸發器。
6. **`level` 與金額欄位的額外 CHECK**：`start_price > 0`、`current_price >= start_price`、`bids.amount > 0`、
   `base_value > 0`，用於在資料庫層擋住明顯錯誤的資料。
7. **帳本重複寫入的處理**：`INSERT ... ON CONFLICT DO NOTHING`，影響列數為 0 時回傳 `ErrDuplicateEntry`，
   由呼叫端的交易回滾，避免餘額被更新兩次。

## 規則細節

8. **起標價**以整數運算 `base * (20 + level) / 20`（向下取整），等同 `base * (1 + level/20)` 取整數，且不使用浮點數。
9. **物品生成**：每個區間 `b` 的物品等級範圍為 `[10b, 10b+9]`（區間 0 為 `[1, 9]`，不存在 0 級物品）。
   候選模板為 `min_level <= 區間上限` 者，先洗牌後不重複抽取 `ITEMS_PER_BRACKET` 件（候選不足時才循環重用）；
   物品等級在 `[max(區間下限, 模板 min_level), 區間上限]` 內均勻隨機。
10. **模板資料**：32 個模板（8 種類型 × 4 個階級，min_level 為 1、15、30、50，涵蓋 1 到 50），名稱為繁體中文。
11. **結標時間由資料庫計算**：建立拍賣時傳入隨機持續毫秒數，SQL 以 `now() + duration` 計算 `end_at`；
    Go 端的亂數只決定持續時間，不使用 `time.Now()`。
12. **時間區間**：SQL 以 `end_at - now()` 計算剩餘毫秒（下限 0），Go 端以純函式 `Bands.Of` 換算為區間。
    API 只回傳區間，不回傳剩餘毫秒或 `end_at`。
13. **拍賣列表排序**：`sort` 支援 `ending`（預設，依結標時間由近到遠，只洩漏相對順序，不洩漏時間）、
    `price_asc`、`price_desc`、`level_desc`。

## 出價與結算

14. **「是否已結標」在出價時使用 `clock_timestamp()`**：規格要求以資料庫時間判斷。`now()` 在 PostgreSQL 中等於
    「交易開始時間」，若出價交易在等待拍賣列鎖的期間跨過結標時間，`now()` 仍是舊值，會讓結標後的出價被接受。
    因此取得列鎖後，在同一個查詢中以 `clock_timestamp() < end_at` 判斷；仍然是資料庫時鐘，只是取「當下」而非「交易開始」。
    `bids.created_at` 也使用這個同一時間點，所以「所有出價的 `created_at` 都早於 `end_at`」可以被精確驗證。
    結算端（`end_at <= now()`）依規格使用 `now()`：結算交易的第一個查詢緊接著開始，且結算與出價共用同一把拍賣列鎖，
    不會產生不一致。
15. **冪等鍵重放**：先查一次；取得拍賣列鎖後再查一次（避免並發重送時第二個請求先被
    `ErrAlreadyTopBidder` 擋下而不是回傳原結果）；`INSERT ... ON CONFLICT DO NOTHING` 作為最後防線。
    同一筆出價（拍賣與金額都相同）的重放一律回傳原本的結果，不重新驗證；同一把鍵若被用在不同拍賣或不同金額，
    回傳 `ErrIdempotencyKeyReused`（422 `idempotency_key_reused`），避免呼叫端把舊結果誤認為新出價成功。
    被拒絕的出價不會留下紀錄，因此不佔用該把鍵。
16. **結算批次的鎖**：規格的第一步查詢（`FOR UPDATE SKIP LOCKED`）只用來挑出待結算的 id，
    其鎖在該語句的交易結束時釋放；每場拍賣再於獨立交易中以 `FOR UPDATE SKIP LOCKED` 重新鎖定並再次確認
    `status = 'active' AND end_at <= now()`。若讓外層交易持鎖，內層交易會等待自己外層的鎖而卡死。
17. **前一位出價者的出價**：因為鎖定拍賣列後，該拍賣最新的一筆 bid 必定是目前最高出價，
    解凍時以 `ORDER BY id DESC LIMIT 1` 取得該筆 bid 的 id 與金額，並驗證金額等於 `current_price`。
18. **驗證順序**：依規格為「狀態／是否結標 → 是否為最高出價者 → 等級區間 → 金額」。額外的 `ErrUserNotFound`
    （玩家不存在）與 `ErrMissingIdempotencyKey` 也是 sentinel error。玩家等級在驗證時不加鎖讀取
    （本里程碑沒有升級機制，等級不會改變）。
19. **無人出價流標**：`status = 'expired'`，物品維持無主，不寫 inbox、不寫帳本。
20. **inbox 訊息**：結算時寫入英文訊息（含拍賣編號與價格）；前端使用結構化欄位（物品、花費、時間）而不是顯示這段文字。
    「花費」由 inbox 關聯到 `auctions.current_price` 取得（結算後不再變動）。

## 刷新與 worker

21. **刷新排程由資料庫決定**：worker 每秒檢查一次，`RefreshIfDue` 在交易內取得 advisory lock，
    僅當「最新一輪的 `started_at` 距今 ≥ `REFRESH_INTERVAL`（資料庫時鐘）」或尚無任何回合時才建立新一輪。
    因此重啟 worker、或同時開多個 worker，都不會在同一個間隔內建立兩輪。
    `POST /api/dev/refresh` 與 `make seed` 則無條件刷新一輪。
22. **結算迴圈**：每 `SETTLE_INTERVAL` 執行一次；若回傳的批次是滿的，立即再跑，直到清空才等下一個間隔。
    單場結算失敗不會中斷整批，錯誤會彙整後記錄。

## HTTP API

23. **身分**：正式身分只來自 session cookie（見「登入驗證」）。僅 `APP_ENV=dev` 時讀取 `X-Dev-User-Id`，且優先於 cookie；
    `/api/users` 與 `/api/dev/*` 在非 dev 時完全不註冊（404）。瀏覽拍賣（列表、單場）不需要身分；
    沒有身分時 `is_mine` / `i_have_bid` 為 false。
24. **列表預設列出所有區間**：「預設為目前玩家區間」是前端行為（以玩家所屬區間作為篩選初始值）；
    API 在沒有 `bracket` 參數時回傳所有區間的進行中拍賣。
25. **出價請求本文**：`{"amount": <整數>}`；浮點數、字串、缺少欄位或多餘資料一律 400 `invalid_request`。
    `Idempotency-Key` 最長 200 字元。成功回 200（重放時 `replayed: true`），不使用 201。
26. **拍賣列表與單場回應多一個 `has_bids`**（規格欄位清單已包含）。已結算／流標的拍賣不出現在列表，但仍可由 `GET /api/auctions/{id}` 取得。
27. **錯誤碼**：`bid_too_low`、`already_top_bidder`、`auction_ended`、`insufficient_gold`、`level_bracket_mismatch`、
    `auction_not_found`、`missing_idempotency_key`、`idempotency_key_reused`、`invalid_request`、`unauthorized`、`invalid_credentials`、`too_many_attempts`、`name_taken`、
    `invalid_name`、`invalid_password`、`server_busy`、`wrong_password`、`rate_limited`、`too_many_registrations`、`supply_not_ready`、`cross_origin`、`not_found`、`internal_error`。
    HTTP 方法不符的請求也回 JSON 格式的 404（沒有 405）。
28. **帳本分頁**：以 `before_id`（keyset）分頁，`limit` 預設 50、最大 200；回應含 `next_before_id`（沒有下一頁時為 null）。

## 前端

29. **開發模式扮演的玩家只存在 React state**（重新整理後取消扮演），兩個瀏覽器分頁因此可以各自扮演不同玩家。
    真正的登入由 cookie 決定，同一個瀏覽器的分頁共用。
30. **出價輸入框**：玩家沒有手動編輯時，輸入框會跟著最新的 `min_next_bid` 更新；
    編輯後保持玩家輸入，直到出價成功或收到 `bid_too_low`（此時改為新的 `min_next_bid`）。
31. **玩家只能對自己區間出價**：前端在區間不符時停用出價按鈕並說明原因；後端仍會以
    `level_bracket_mismatch`（422）擋下。畫面如何更新見「即時更新」。
    出價結果不明（網路中斷、5xx）時，以相同玩家、拍賣、金額重送會沿用原本的冪等鍵；收到成功或 4xx 後才換新鍵。
32. **等級區間選單固定為 0–5**（對應預設 `BRACKET_MIN=0`、`BRACKET_MAX=5`）。

## 測試與壓測

33. **併發測試的有效性以「突變」驗證**：把 `LockUsers` 的排序拿掉，死結測試立即出現
    `deadlock detected (SQLSTATE 40P01)`；把出價的結標判斷由 `clock_timestamp()` 改回 `now()`，
    結標瞬間測試會抓到結標後被接受的出價。兩者驗證後都已還原。
34. **`-race` 與 cgo**：`go test -race` 需要 C 編譯器；`go` 容器使用官方 `golang` 映像（含 gcc）並設定 `CGO_ENABLED=1`。
35. **k6 煙霧測試使用獨立資料庫與獨立 server 容器**：`k6/run-smoke.sh` 透過 `cmd/k6prep` 建立臨時資料庫
    （50 位已有 session 的同區間玩家＋一場拍賣），啟動另一個 `server` 容器（`ah-smoke-server`，`APP_ENV=prod`，走真正的 session 驗證）連到它，以 `grafana/k6` 容器跑測試，
    跑完後對該資料庫執行 reconcile 並刪除資料庫。
    這樣不會污染開發資料，也讓數字可重現。
36. **煙霧測試的出價增額為線性（`BID_INCREMENT_PERCENT=0`、`BID_INCREMENT_MIN=10`）**：預設 5% 的增額讓價格
    指數成長，約數百筆成功出價後就超過任何玩家的餘額，之後只剩「金幣不足」。為了讓 30 秒內持續測到真實的成功出價路徑，
    壓測使用線性增額；數字與影響見 `docs/benchmarks.md`。

## 登入驗證

37. **帳號密碼＋伺服器端 session，不用第三方登入或 JWT**：不需要申請外部帳號，登出也能立即生效。
    cookie 內是 256 位元亂數，資料庫（`sessions`）只存它的 SHA-256。cookie 為 `HttpOnly`、`SameSite=Lax`，
    非 dev 時再加 `Secure` 與 `__Host-` 前綴。寫入請求另以標準函式庫的 `http.CrossOriginProtection` 擋下跨來源請求。
38. **每個請求以主鍵查一次 session，不做快取**：曾試過行程內快取，壓測看不出差別（見 `docs/benchmarks.md`），
    而快取會讓其他伺服器上的登出延後生效，因此移除。有效期限固定（`SESSION_TTL`），不在每次請求延長，避免讀取路徑產生寫入。
    worker 每小時刪除過期的 session。
39. **密碼以 Argon2id 雜湊**（19 MiB、2 回合，OWASP 的最低建議），存在獨立的 `user_credentials` 表，讀取玩家時不會載入。
    同時進行的雜湊數不超過 CPU 數的一半，避免大量登入搶走出價所需的 CPU；排隊超過 5 秒回 503。
40. **每個名稱 5 分鐘內最多 10 次登入嘗試**，登入成功即歸零。計數在各 server 行程的記憶體中。
    代價是別人可以故意鎖住某位玩家的登入，但已登入的 session 不受影響。
41. **`APP_ENV` 預設改為 `prod`**：忘記設定時得到的是需要登入的版本，而不是任何人都能扮演別人的版本。
    `make seed` 在非 dev 時不建立種子玩家，因為他們的密碼是公開的。
42. **玩家名稱**：先做 NFKC 正規化，2–20 個字，只允許文字、數字、`-`、`_`；不分大小寫唯一（`lower(name)` 唯一索引）。
43. **新玩家為 1 級、10000 金幣**（`STARTING_LEVEL`、`STARTING_GOLD`）：金幣與種子玩家相同，並寫入帳本。
    目前沒有升級機制，所以新玩家都在 0–9 級區間。

## 金幣來源

44. **定期補給，不做物品賣回**：得標金額歸系統，所以金幣只出不進。賣回價必須低於起標價，否則可以套利，
    因此賣回只能退回一部分花費，花光金幣的玩家仍然沒有收入；定期補給才是真正的來源。
    賣回可以之後再加，讓物品多一個用途。
45. **數值**：每 4 小時一次，金額 `500 + 100 × 等級`（`SUPPLY_*`）。1 級每次 600，約為 0–9 級區間 6 件物品的起標價，
    每天全領 3600。隨等級增加是因為高等區間的物品貴得多。
46. **不累積**：不論離開多久都只領一份，下一次從領取的時間重新計算，所以離線帳號不會囤積金幣。
47. **防止重複領取**：`users.supplied_at` 與 `supply_count` 以一個條件式 `UPDATE` 更新，併發請求等到列鎖後會重新判斷條件，
    只有一個成功；帳本再以 `('supply', supply_count)` 的唯一鍵作為最後防線。重送只會得到 409，不需要冪等鍵。
    只鎖玩家自己的列，不影響其他玩家出價，也不會和出價或結算死結。時間由資料庫時鐘判斷。
48. **大量註冊刷金幣**：金幣和物品都不能在玩家之間轉移（得標金額歸系統），所以分身的金幣不會流到主帳號。
    新帳號也要先等一個間隔才能領。剩下的風險是用分身的金幣哄抬價格，由註冊的依 IP 限流處理（見「公開上線」）。
    **如果之後加入玩家之間的交易或由玩家上架拍賣，這個前提就不成立，必須重新評估。**

## 高併發

49. **取得拍賣列鎖前先擋掉過低的出價**：先用一個不加鎖的查詢讀價格，已低於最低價就直接回 `bid_too_low`。
    價格只升不降，所以低於舊的最低價，必定也低於目前的最低價，讀到舊資料不會錯擋有效出價；其餘情況仍由鎖內的檢查決定。
    價格與「這把冪等鍵是否已有出價」必須在同一個查詢（同一個快照）內讀取，否則重試可能看到新價格、卻沒看到自己已成立的出價，
    而被誤判為過低。已結標、已是最高者、區間不符、重用鍵的情況也交給鎖內檢查，錯誤碼的優先順序因此不變。
    預檢與交易共用同一條連線，原因與數字見 `docs/benchmarks.md`。

## 即時更新

50. **SSE，不用 WebSocket**：出價已走一般 HTTP，只需要伺服器單向推送。SSE 就是一個長時間的 GET，
    直接沿用 session cookie、nginx 與既有的錯誤處理，也不需要新套件。前端以 `EventSource` 接收 `GET /api/events`。
51. **跨程序以 PostgreSQL LISTEN/NOTIFY 傳遞**，不引入 Redis：`worker` 的結標、另一台 `server` 的出價或登出都走同一條路。
    通知只含「哪些拍賣、玩家、session 變了」，內容由收到的 server 重新讀取，所以客戶端只會看到已提交的狀態，順序與合併也不會造成錯誤。
52. **NOTIFY 在提交之後另外送，不放在出價交易內**：PostgreSQL 讓含有 NOTIFY 的交易在整個叢集中一次只能提交一個，
    連不同拍賣的出價都會互相等待。磁碟刷寫需要 2 ms 時，分散在 200 場拍賣的出價從約 2,200/s 掉到約 385/s；
    提交後才送則量不出差別（見 `docs/benchmarks.md`）。每個程序合併變動，最多每 50 ms 送一次。
53. **通知可以遺失，狀態不會錯**：行程在提交與通知之間當掉、或 LISTEN 斷線時會漏通知。因此 server 每 2 秒重讀一次所有進行中的拍賣、
    只送出有差異的部分（時間區間的變化與新回合也由此得知），每 30 秒重送連線中玩家的狀態；LISTEN 重連後立即全部重讀。
54. **資料庫負擔與觀看人數無關**：每台 server 由一個 goroutine 讀取變動（最多每 100 ms 一次），同一份公開資料送給所有連線。
    `is_mine`、`i_have_bid` 由前端以領先者名稱推得（名稱唯一且本來就公開）。金幣等私人資料是另一個 `me` 事件，只送到該玩家自己的連線。
55. **慢速客戶端直接斷線**：每條連線最多積 32 個事件，滿了就關閉，由客戶端重連後取得目前狀態；送事件的 goroutine 從不等待任何人。
    每次寫入期限 10 秒。每個 server 最多 10,000 條連線，超過回 503，前端退回輪詢。
56. **登出後連線失效**：登出會通知所有 server 關閉該 session 的連線，過期的 session 由每 30 秒一次的檢查關閉。
    連線先登記再驗證 session，所以剛好在兩者之間登出也不會漏掉。
57. **斷線與重連**：連上後的第一個事件是 `ready`，前端收到才重抓列表與包裹，之後的變動都由事件補上。
    HTTP 回應可能比事件舊，因此合併時價格只升、時間區間只減、已結束的拍賣不會復活。
    重連間隔由 1 秒倍增到 30 秒並加上隨機，避免伺服器重啟時同時湧入；斷線期間每 5 秒輪詢。伺服器每 15 秒送 `ping`，40 秒沒有任何事件即視為斷線。
58. **看不見的分頁會關閉連線**：HTTP/1.1 下瀏覽器對同一網站只開 6 條連線，由所有分頁共用；若背景分頁也佔用，第 7 個分頁就完全載入不了。
59. **包裹仍未分頁**：現在只在載入、重連與得標時才抓取，不再每 2 秒整份重抓。物品很多時仍應加上分頁。

## 公開上線

60. **限流在 server 內做，不在 nginx 或 Caddy**：註冊只計算成功建立的帳號（名稱重複、格式錯誤會退還額度），代理看不出這個差別；
    也能回傳一致的 JSON 錯誤與 `Retry-After`，並且有測試。計數在各 server 行程的記憶體中，多台時每台各算各的，上限等於乘上台數；重啟即歸零。
    每種限制最多記 100,000 個位址，滿了只淘汰最不需要的項目，不整份清空，否則攻擊者可以藉此重置所有限制。
61. **數值**（每個 IP）：建立玩家每小時 5 個；登入、註冊、改密碼合計每 5 分鐘 30 次；所有請求每秒 50 個、可短暫累積到 200 個；即時連線 100 條。
    家庭、學校和行動網路常共用一個 IP，所以一般請求和連線放得很寬，只擋洪水式的請求；註冊最緊，因為分身可以哄抬價格。
    這只提高大量註冊的成本，擁有許多 IP 的人仍可繞過；要更嚴格就需要 email／手機驗證或 CAPTCHA。
    IPv6 以 /64 為單位計算，因為一個用戶通常就有整個 /64，逐一位址計算等於沒有限制。
62. **真實 IP 只從自己的代理取得**：Caddy 會丟棄客戶端送來的 `X-Forwarded-For` 並寫入它看到的位址，nginx 取其中最後一個、覆寫 `X-Real-IP`，
    server 只在連線來自 `TRUSTED_PROXIES` 時相信它。每一段都只能由前一段連到（埠只綁在 loopback，或不開放），所以偽造標頭沒有作用。
    nginx 對 `X-Forwarded-For` 的信任只在 `docker-compose.prod.yml` 開啟；開發時 nginx 直接對外，信任它就等於可以偽造。
63. **即時連線（SSE）不會被一般限流中斷**：建立連線只算一個請求，之後的事件不計。被限流或超過連線數時，前端本來就會退回輪詢並延後重連。
64. **更改密碼會結束所有 session，並換發目前這個**：保留原 session 的話，偷到 cookie 的人仍然是登入狀態。
    登入在寫入 session 時會確認密碼雜湊沒有變，並鎖住該列，因此與更改密碼同時進行的舊密碼登入不會留下有效的 session。
    同一個瀏覽器的其他分頁沿用新 cookie；它們的舊串流不立即通知，由每 30 秒的檢查關閉，否則可能在新 cookie 到達前就顯示登入畫面。
65. **忘記密碼由管理者重設**（`make reset-password`）：沒有收集 email，也沒有寄信服務，所以由管理者在主機上執行並把隨機密碼交給玩家。
    不做成 HTTP API，就不需要管理者帳號和額外的攻擊面。之後若要自助重設，需要先決定是否收集 email。
66. **HTTPS 用 Caddy**：自動申請、更新憑證並轉址，設定只有幾行；nginx 仍負責靜態檔與 SSE 代理。它使用主機網路，
    因為經過 Docker 的埠轉送時，IPv6 客戶端可能都顯示為閘道位址，會被當成同一個人。
    HSTS 先設 30 天，確認穩定後再延長，因為瀏覽器會記住它，期間無法退回 HTTP。
67. **PostgreSQL 與 API 的埠預設只綁在 127.0.0.1**：開發用的資料庫密碼是公開的，Docker 開放的埠又會繞過主機防火牆。

## 外觀

68. **羅馬競技場風格，素材全部自製**：場景與 32 種物品插圖都是為本專案繪製的 SVG（`web/src/assets`），沒有使用其他遊戲的素材。
    物品名稱與插圖的對應在 `web/src/art.ts`；`internal/item/templates.go` 新增物品時要一起加，沒加的物品會顯示同類型最基本的插圖。
69. **標題字體只收錄用得到的字**：完整的中文字體有數 MB，因此只為標題與物品名稱內嵌約 26 KB 的 Noto Serif TC 子集（OFL 授權），
    其餘文字（價格、玩家名稱）用系統字體。增加字的方法見 `web/src/assets/fonts/README.md`。
70. **列表不使用動畫**：列表會頻繁即時更新，因此插圖是靜態圖片，領先與被超越只用底色和文字表示。
