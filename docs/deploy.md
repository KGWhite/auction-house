# 部署到主機

照順序做完就能上線，之後更新只要一個指令。每個灰色區塊都可以直接複製貼上。

## 1. 準備

| 項目 | 需要什麼 |
| --- | --- |
| 主機 | Ubuntu 24.04 LTS，建議 2 核心、4 GB 記憶體、40 GB 磁碟，最好只放這個遊戲 |
| 網域 | 在網域商新增一筆 **A 紀錄**，指向主機的對外 IPv4。沒有設定主機的 IPv6 時，不要留 AAAA 紀錄 |
| 防火牆 | 雲端主機的「安全群組」或「防火牆規則」開放 TCP 22（登入用）、80、443，以及 UDP 443 |

前面已經有 Nginx Proxy Manager（NPM）這類反向代理負責 HTTPS 時，網域與防火牆的設定不同，請先看[放在 NPM 後面](#放在-npm-後面)。

如果是家裡的機器，要在路由器把 80 與 443 埠轉到這台主機，而且網路要有固定或可從外面連到的 IP。

用 Cloudflare 管理網域時，請先把那筆紀錄設為「僅 DNS」（灰色雲朵）。經過它的代理時，所有玩家會被當成少數幾個 IP 而一起被限流。

## 2. 登入主機

Windows 請開啟 PowerShell，把帳號和 IP 換成主機商給你的（帳號通常是 `ubuntu` 或 `root`）：

```
ssh ubuntu@203.0.113.10
```

第一次連線會問 `Are you sure you want to continue connecting`，輸入 `yes`。看到 `ubuntu@主機名稱:~$` 就是登入成功，以下指令都在這裡執行。

## 3. 安裝

```bash
sudo apt-get update && sudo apt-get install -y git make curl
```

```bash
sudo git clone https://github.com/KGWhite/auction-house.git /opt/auction-house
```

```bash
cd /opt/auction-house && sudo ./deploy.sh install
```

最後一個指令會問你三件事：

1. **網域**：輸入 `game.example.com` 這樣的名稱。
2. **前面有沒有另一個反向代理**：沒有就直接按 Enter。
3. **顯示的 IP 是不是這台主機**：是就輸入 `yes`。不是的話按 Enter 取消，先到網域商修正。

資料庫密碼會自動產生，存在主機的 `/opt/auction-house/.env`，不用記，也不要貼給別人。

整個過程約 5–20 分鐘，「建置遊戲」那一步會安靜很久。成功時最後一行是：

```
安裝完成：https://game.example.com
```

用瀏覽器打開它，建立一個帳號試玩。中途失敗的話，修正後再執行一次同樣的指令即可，不會重複安裝。

### 放在 NPM 後面

適用於只有一個對外 IP，而且 80 與 443 已經給 NPM 用的情況。憑證由 NPM 管理，遊戲主機只用 http 接收它轉來的連線：

```
玩家 ──https──▶ NPM ──http──▶ 遊戲主機的 80 埠
```

**NPM 這邊**：網域的 A 紀錄指向 NPM 的對外 IP，再新增一個 Proxy Host：

| 項目 | 設定 |
| --- | --- |
| Scheme / Forward Hostname / Port | `http`、遊戲主機的內網 IP、`80` |
| Cache Assets | 關閉 |
| SSL | 申請 Let's Encrypt 憑證，開啟 Force SSL 與 HTTP/2 |
| Advanced | `proxy_buffering off;` 與 `proxy_read_timeout 60s;` |

- 遊戲主機的內網 IP 要固定，路由器不要把任何埠直接轉到它。
- NPM 要看得到玩家真正的 IP（在它的 access log 裡是 `[Client …]`）。如果都是同一個內網 IP，所有玩家會被當成同一人而一起被限流。
- NPM 預設每個 CPU 核心只能同時服務約 250 位玩家，因為每個 nginx 行程只有 512 條連線，而每位在線玩家用掉兩條。人數多時，在 NPM 的資料目錄新增 `nginx/custom/events.conf`，內容是 `worker_connections 16384;`，再重新啟動 NPM。

**遊戲主機這邊**：安裝時的第二個問題，輸入 **NPM 連到這台主機時使用的內網 IP**（不是遊戲主機自己的 IP，也不是對外 IP），之後就不會再問第三個問題。遊戲只接受從這個 IP 來的連線，並且只相信它回報的玩家 IP。

安裝的最後會從外面的網址檢查一次，之後也可以用 `sudo auction status` 查看「對外」那一行。如果它說 NPM 實際上是從另一個 IP 連進來，確認那就是 NPM 之後，修改 `.env` 的 `UPSTREAM_PROXY`，再執行一次安裝，資料不會受影響：

```bash
sudo nano /opt/auction-house/.env
```

```bash
sudo auction install
```

## 4. 更新

可以每次自己執行指令，也可以開啟[自動更新](#自動更新)。手動更新時，先在 GitHub 確認 `main` 最新的檢查是綠色勾勾，再登入主機執行：

```bash
sudo auction update
```

它會依序：建置新版（玩家可以繼續玩）→ 暫停遊戲 → 備份資料庫 → 更新 → 檢查遊戲與金幣帳本 → 重新開放。測試時暫停約 15 秒，資料多了會變長。成功時最後一行是：

```
更新完成（1a2b3c4 這一版的說明），暫停了 15 秒。
```

任何一步失敗都會**自動回到前一版**，最後會顯示「已回到前一版」，並指出紀錄檔的位置。把畫面上的錯誤訊息貼給 Claude 就好。更新途中 SSH 斷線沒有關係，它會自己做完，重新登入後用 `sudo auction status` 查看結果。

更新後才發現有問題，可以手動回到前一版（只能回一版）：

```bash
sudo auction rollback
```

如果那次更新改過資料庫結構，資料也會回到更新前，之後的遊玩紀錄會消失。執行前會先說明並請你確認。

### 自動更新

開啟後，在 GitHub 按下合併就好，不必再登入主機。每台主機各自開關，預設關閉：

```bash
sudo auction auto-update on
```

已經在執行的主機如果還沒有這個指令，先執行最後一次 `sudo auction update`。

主機每 2 分鐘查看一次 GitHub。`main` 有新版而且自動檢查是綠色勾勾時，執行和手動更新相同的流程，包含更新前備份與失敗自動回復。
從合併到更新完成通常是 5–15 分鐘，其中玩家只會中斷不到一分鐘。

| 情況 | 會怎麼做 |
| --- | --- |
| 連續合併好幾個 PR | 盡量合成一次更新 |
| 只改文件、測試或 `deploy.sh` | 直接換上，遊戲不中斷 |
| 自動檢查沒有通過 | 不安裝。重新執行檢查並通過後，半小時內會裝上 |
| 新版啟動失敗 | 回到前一版，不再重試這一版，等下一次合併 |
| 建置失敗（例如網路問題） | 玩家不受影響，每小時重試，最多 3 次 |
| 執行過 `sudo auction rollback` | 跳過退回的那一版，等下一次合併 |
| 正在手動更新、備份或還原 | 等它做完 |

- **能合併到 `main` 的人，等於能在主機上以最高權限執行任何程式**，請為 GitHub 帳號開啟[兩步驟驗證](https://github.com/settings/security)。
- 更新時間就是合併時間，玩家正多的時候請晚一點再合併。
- 設定過[通知](#監控與通知)時，更新成功或失敗都會通知。沒有設定也能自動更新，用下面的指令看最近的結果：

```bash
sudo auction auto-update
```

關閉後仍可手動更新：`sudo auction auto-update off`。

## 5. 備份

安裝後，每天凌晨 4 點（台北時間）會自動備份，保留最近 14 份。更新和還原之前也會自動備份。立刻備份一份：

```bash
sudo auction backup
```

**備份和遊戲在同一台主機上，主機壞了會一起消失**，請定期下載一份到自己的電腦。在主機上執行（取出最新的一份）：

```bash
sudo sh -c 'install -m 600 -o "$SUDO_USER" "$(ls -t /opt/auction-house/backups/*.dump | head -n 1)" "$(getent passwd "$SUDO_USER" | cut -d: -f6)/auction.dump"'
```

再到自己電腦的 PowerShell 執行：

```
scp ubuntu@203.0.113.10:auction.dump .
```

備份裡有所有玩家的資料與加密過的密碼，請不要公開或傳給別人。

### 還原

```bash
sudo auction restore
```

它會列出主機上的備份，輸入編號再輸入 `yes`。目前的資料會先另外備份一份。還原會關閉[測試模式](#測試模式)，需要時再重新開啟。

換新主機時：先在新主機完成安裝，把備份傳過去（`scp auction.dump ubuntu@新IP:`），再執行：

```bash
sudo auction restore ~/auction.dump
```

## 6. 日常操作

| 想做的事 | 指令 |
| --- | --- |
| 查看是否正常 | `sudo auction status` |
| 查看自動更新的結果 | `sudo auction auto-update` |
| 看在線人數與主機負載 | `sudo auction monitor` |
| 看即時紀錄（按 Ctrl+C 離開） | `sudo make -C /opt/auction-house logs` |
| 玩家忘記密碼 | `sudo make -C /opt/auction-house reset-password NAME=玩家名稱` |
| 修改設定 | `sudo nano /opt/auction-house/.env`，可用的項目見 `.env.example` |
| 讓設定生效 | `sudo make -C /opt/auction-house up` |
| 更新主機系統 | `sudo apt-get update && sudo apt-get upgrade -y`（遊戲可能中斷一下） |
| 停止遊戲 | `sudo make -C /opt/auction-house down` |

- **不要執行 `make clean`**，它會刪除整個資料庫。
- 只改 `.env`，不要改主機上的其他檔案，否則更新會停下來。
- 主機重新開機後，遊戲會自動啟動。
- `update` 不會更新 PostgreSQL。要套用它的小版本（同樣是 19），先備份，再執行：
  `cd /opt/auction-house && sudo docker compose pull postgres && sudo make up`

### 監控與通知

主機每分鐘檢查一次遊戲，並記錄在線人數、錯誤、出價速度、CPU、流量、記憶體與磁碟。新安裝的主機會自動開啟；
原本就在執行的主機，更新後執行一次 `sudo auction monitor on` 即可。查看目前的數字與今天的最高人數：

```bash
sudo auction monitor
```

要在出問題時收到通知，先準備一個通知網址，兩種擇一：

- **手機（ntfy）**：安裝 ntfy App，訂閱一個別人猜不到的主題名稱，例如 `auction-` 加上一串亂碼。網址是 `https://ntfy.sh/主題名稱`。
- **Discord**：頻道設定 → 整合 → Webhook → 新增，再複製 Webhook 網址。

```bash
sudo auction monitor on '通知網址'
```

設定時會先送出一則測試通知。知道網址的人也能看到或送出通知，請不要公開。

| 會通知的情況 | 持續多久 |
| --- | --- |
| 網站沒有回應 | 3 分鐘 |
| 伺服器錯誤達 1%，而且每分鐘至少 5 個 | 3 分鐘 |
| 拍賣到期卻沒有結標 | 3 分鐘 |
| 出價變慢（95% 的出價需要 1 秒以上） | 5 分鐘 |
| CPU 達 70% | 10 分鐘 |
| 在線達 3,000 人 | 3 分鐘 |
| 記憶體剩不到 5%，或磁碟剩不到 10% | 5 分鐘 |
| 超過 30 小時沒有新的備份 | 立刻 |

同一個問題每天最多通知一次，恢復後會再通知。更新或還原期間不檢查。
在線人數只算正開著遊戲畫面的人，切到別的分頁或 App 就不算。每月一個紀錄檔，在 `/opt/auction-house/backups/monitor/`，保留約 3 個月。

**整台主機關機、斷網，或只有外面的反向代理、網域出問題時，這個監控不會發現**，因為它就在主機上執行，而且只檢查到主機本身。
需要的話，另外用外部的網站監測服務（例如 UptimeRobot）定時開啟 `https://你的網域/api/session`。

關閉監控：`sudo auction monitor off`。

### 測試模式

讓你自己的帳號在正式網站上快一點試玩。預設關閉，其他玩家看不到，也用不了：

```bash
sudo auction test-mode on 玩家名稱
```

重新整理網頁後，名稱旁邊會出現「測試模式」：

- 地下城輸了不會用掉當天的次數，遠征也不限次數。
- 出價後會多一個「立刻結標（測試）」按鈕，照正常流程結標，由最高出價者付款並得到物品。只要有測試帳號以外的人出過價就會被拒絕，以免搶走其他玩家的機會。

花掉的金幣、得到的物品、經驗與通關獎金都是真的，關閉後仍會保留。不想影響平常玩的帳號時，請另外註冊一個來測試。

不加參數會列出目前開啟的帳號。測試完用 `off` 全部關閉：

```bash
sudo auction test-mode off
```

### 安裝成 App

遊戲可以裝到手機主畫面或電腦桌面，用自己的視窗開啟。需要 HTTPS，主機上不用另外設定。

- **Android（Chrome）**：登入後按名稱旁的「安裝遊戲」，或用瀏覽器選單的「安裝應用程式」／「加到主畫面」。
- **Windows（Chrome、Edge）**：登入後按「安裝遊戲」，或按網址列右側的安裝圖示。
- **iPhone、iPad（Safari）**：分享 →「加入主畫面」。

`sudo auction update` 之後，玩家下次開啟就是新版；正開著遊戲的人會看到「遊戲有新版本」，不必重新安裝。
App 綁定網域：換網域後要從新網域再裝一次，舊的可以移除。

## 7. 常見問題

**「還沒有 HTTPS 憑證」**：遊戲已經啟動，只是 Let's Encrypt 還連不到主機。確認網域指向正確的 IP，且防火牆開放 80 與 443。修正後會自動重試，用 `sudo auction status` 查看，看原因則用：

```bash
cd /opt/auction-house && sudo docker compose logs --tail 30 caddy
```

**網頁顯示「Only the reverse proxy set as UPSTREAM_PROXY may connect here」**：`UPSTREAM_PROXY` 和 NPM 實際使用的 IP 不同，見[放在 NPM 後面](#放在-npm-後面)。不經過 NPM、直接用內網 IP 連遊戲主機時不能玩（空白頁或這個訊息）是正常的，請用網域。

**「80 或 443 埠已被其他程式使用」**：主機上已有其他網站程式，常見的是 Apache 或 nginx。確定不需要它們時：`sudo systemctl disable --now apache2 nginx`。

**「上一次更新中途中斷」**：例如更新時主機斷電。執行 `sudo auction rollback` 恢復，再重新更新。

**「磁碟只剩…」**：用 `sudo docker system df` 查看用量。`sudo docker builder prune -af` 可以清掉建置快取，不影響遊戲資料，只是下次更新會比較久。
