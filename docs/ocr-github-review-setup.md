# OpenCodeReview（OCR）GitHub PR 自動審查設定

本文件對應 `.github/workflows/ocr-review.yml`，整理所有可設定的參數、預設值、建議值與設定步驟。

- 工具：[alibaba/open-code-review](https://github.com/alibaba/open-code-review)（CLI 名稱 `ocr`）
- 官方文件：<https://open-codereview.ai/docs>
- Workflow：`.github/workflows/ocr-review.yml`
- 觸發：PR `opened`、`synchronize`、`reopened`

---

## 1. 運作方式

```text
PR 開啟／更新
  → GitHub Actions（pull_request_target）
  → alibaba/open-code-review action
      → 讀取 git diff
      → 呼叫 LLM（OpenCode Go）
      → 產生行內留言 + summary 留言
  → （選用）下載 JSON artifact，依 severity 讓 job 失敗
```

敏感資料只有一個：

- `OCR_LLM_AUTH_TOKEN`（OpenCode API key）放在 **Secrets**

其他設定可放 **Variables** 或 **Secrets**，workflow 的讀取順序是：

```text
vars.<NAME>  →  secrets.<NAME>  →  workflow 內建預設值
```

> 建議最終都搬到 Variables（明文、好管理）。Secrets 只保留 `OCR_LLM_AUTH_TOKEN`。
> 例外：Secrets 不能用在 `if:` 條件，`OCR_FAIL_ON_SEVERITY` 已改由 job-level `env` 讀取。

---

## 2. 前置需求

- GitHub repo 的 Actions 已啟用
- OpenCode Go 訂閱（或可用的付費模型）
- 具備 repo `Settings` 權限的帳號
- 選用：`gh` CLI 已登入（`gh auth status`）

---

## 3. 設定步驟

### 3.1 建立 OpenCode API key

1. 登入 <https://opencode.ai/console>
2. 切到有 **Go 訂閱** 的 workspace
3. 右上角帳號選單 → **API keys**
4. **Create API key**，命名例如 `ocr-github-review`
5. `For` 保持 **Me**，按 **Create**
6. 複製 `oc_sk_...`（只顯示一次）

### 3.2 加入 Secret

Repo → **Settings → Secrets and variables → Actions → Secrets → New repository secret**

```bash
gh secret set OCR_LLM_AUTH_TOKEN --repo <owner>/<repo>
```

### 3.3 加入 Variables（選用）

全部都有預設值，不設也能跑。要覆寫時：

```bash
gh variable set OCR_LLM_URL --repo <owner>/<repo> \
  --body "https://opencode.ai/inference/go/openai/v1/chat/completions"
gh variable set OCR_LLM_MODEL --repo <owner>/<repo> --body "subq-savant-1.4-free"
gh variable set OCR_FAIL_ON_SEVERITY --repo <owner>/<repo> --body "critical"
```

查看：

```bash
gh variable list --repo <owner>/<repo>
gh secret list --repo <owner>/<repo>
```

> Variables 是明文，會出現在 log 與 UI；**不要**把 API key 放這裡。

### 3.4 確認 Actions 權限

Repo → **Settings → Actions → General → Workflow permissions**：

- 至少 **Read repository contents**
- 不需要「Allow GitHub Actions to create and approve pull requests」

Workflow 本身已宣告：

```yaml
permissions:
  contents: read
  pull-requests: write
```

只有 `OCR_RESOLVE_OUTDATED=true` 時才需要把 `contents` 改成 `write`。

### 3.5 提交 workflow

```bash
git add .github/workflows/ocr-review.yml
git commit -m "ci: add OpenCodeReview PR auto review"
git push
```

### 3.6 測試

1. 開一個非 draft PR，或推新 commit 到既有 PR
2. **Actions → OpenCodeReview PR Review** 查看執行結果
3. 成功後 PR 會出現行內留言與一則 summary
4. 到 PR 的 **Artifacts** 可下載 `ocr-review-result-<run>-<attempt>`

---

## 4. 參數總表

### 4.1 Secret

| 名稱 | 必要 | 建議值 | 說明 |
|---|---|---|---|
| `OCR_LLM_AUTH_TOKEN` | 是 | `oc_sk_...` | OpenCode API key。只放 Secrets。 |

### 4.2 LLM 連線

| Variable / Secret | Action input | 本 workflow 預設 | 建議值 | 說明 |
|---|---|---|---|---|
| `OCR_LLM_URL` | `llm_url` | `https://opencode.ai/inference/go/openai/v1/chat/completions` | 同預設 | OpenCode Go 的 OpenAI 相容 endpoint。Pay-as-you-go 是 `https://opencode.ai/inference`。 |
| `OCR_LLM_MODEL` | `llm_model` | `subq-savant-1.4-free` | 同預設 | 模型 ID。可用模型見 `https://opencode.ai/inference/go/v1/models`。 |
| `OCR_LLM_USE_ANTHROPIC` | `llm_use_anthropic` | `false` | `false` | `false`＝OpenAI 相容協議；只有 Anthropic 原生模型設 `true`。 |
| `OCR_LLM_PROTOCOL` | `llm_protocol` | `''` | `''` | 明確指定 `openai`／`openai-responses`／`anthropic`。有值時覆寫上一項。 |
| `OCR_LLM_AUTH_HEADER` | `llm_auth_header` | `''` | `''` | 自訂認證 header；空值＝`Authorization`。 |
| `OCR_LLM_EXTRA_HEADERS` | `llm_extra_headers` | `x-opencode-session=ocr-pr-<PR 編號>` | 同預設 | 格式 `K=V,K=V`。OpenCode Go 用 session header 做路由與 prompt cache。 |
| `OCR_LLM_EXTRA_BODY` | `llm_extra_body` | `{"thinking": {"type": "disabled"}}` | 同預設，遇 400 再調 | 額外 request body JSON。模型不接受 `thinking` 時改成 provider 支援的格式。 |
| `OCR_LLM_REASONING_EFFORT` | `llm_reasoning_effort` | `''` | `''` 或 `low` | `minimal/low/medium/high/max`。只支援 OpenAI 相容協議；Anthropic 會拒絕未知欄位。 |
| `OCR_LLM_TIMEOUT` | `llm_timeout` | `300` | `300` | 單次 LLM 請求逾時（秒）。 |

### 4.3 審查行為

| Variable / Secret | Action input | 本 workflow 預設 | 建議值 | 說明 |
|---|---|---|---|---|
| `OCR_LANGUAGE` | `language` | `Traditional Chinese` | 同預設 | 留言語言。Action 原生預設是 `English`。 |
| `OCR_EFFORT` | `effort` | `medium` | `medium` | `low` 省額度、`high` 較深入。 |
| `OCR_REVIEW_CONCURRENCY` | `review_concurrency` | `''`（CLI 預設） | `2` | 同時審查的檔案數。太高容易撞 rate limit 或 Go 5 小時上限。 |
| `OCR_REVIEW_TASK_TIMEOUT` | `review_task_timeout` | `15` | `15` | 單檔／單任務逾時（分鐘，1–120）。 |
| `OCR_MAX_TOKENS_BUDGET` | `max_tokens_budget` | `''`（不限） | `''`，額度吃緊再設 | 單次 review 總 token 上限。超過的檔案會標為 `failed(budget)`。 |
| `OCR_BACKGROUND` | `background` | `''` | `''` | 背景模式；大型 changeset 才需要。 |
| `OCR_RULE` | `rule` | `''` | 有規則檔再設 | 自訂規則 JSON 路徑，例如 `.opencodereview/rule.json`。 |
| `OCR_FULL_REVIEW` | `full_review` | `false` | `false` | 即使啟用 checkpoint，也強制完整重審一次。手動重審時設 `true`。 |
| `OCR_CHECKPOINT_RANGE` | `checkpoint_range` | `true` | `true` | 同一 PR 再 push 時只審新 commit。需要 `sticky_summary`。Action 原生預設是 `false`，本 workflow 改成 `true` 以節省額度。 |

### 4.4 留言發佈

| Variable / Secret | Action input | 本 workflow 預設 | 建議值 | 說明 |
|---|---|---|---|---|
| `OCR_STICKY_SUMMARY` | `sticky_summary` | `true` | `true` | summary 留言原地更新，不重複累積。 |
| `OCR_INCREMENTAL` | `incremental` | `true` | `true` | 只貼未與既有 bot 留言重疊的行內留言，不刪歷史。Action 原生預設是 `false`。 |
| `OCR_INCREMENTAL_OVERLAP_MODE` | `incremental_overlap_mode` | `inclusive_iou` | `inclusive_iou` | 以行範圍 IoU 判斷重疊；`legacy` 為舊行為（原生預設）。 |
| `OCR_INCREMENTAL_OVERLAP_THRESHOLD` | `incremental_overlap_threshold` | `0.5` | `0.5` | IoU 門檻，`(0, 1]`。原生預設 `0.6`。 |
| `OCR_RESOLVE_OUTDATED` | `resolve_outdated` | `false` | 先 `report`，確認後 `true` | 解決已過期的 bot thread。`true` 需要 `permissions.contents: write`。 |
| `OCR_REVIEW_COMMENT_BATCH_SIZE` | `review_comment_batch_size` | `50` | `50` | 每次 `createReview` 最多帶幾則行內留言。 |
| `OCR_ROUTE_SEVERITY_BELOW` | `route_severity_below` | `''` | `''` 或 `low` | 把等於或低於此等級的發現轉到 summary，不會丟棄。 |
| `OCR_ROUTE_CATEGORIES` | `route_categories` | `style,documentation` | 同預設 | 把指定類別轉到 summary。可用：`bug,security,performance,maintainability,test,style,documentation,other`。 |

### 4.5 執行環境與輸出

| Variable / Secret | Action input | 本 workflow 預設 | 建議值 | 說明 |
|---|---|---|---|---|
| `OCR_VERSION` | `ocr_version` | `1.15.0` | `1.15.0` | npm 套件 `@alibaba-group/open-code-review` 版本，最低 `1.9.6`。Action 原生預設是 `latest`。 |
| `OCR_NODE_VERSION` | `node_version` | `24` | `24` | `actions/setup-node` 使用的 Node 版本。 |
| `OCR_STREAM_PROGRESS` | `stream_progress` | `true` | `true` | 即時把進度寫到 Actions log。原生預設 `false`。 |
| `OCR_UPLOAD_ARTIFACTS` | `upload_artifacts` | `true` | `true` | 上傳 `ocr-result.json` 與 stderr。使用 severity gate 時必須保持開啟。 |

### 4.6 Workflow 層級控制（不是 Action input）

| Variable / Secret | 預設 | 建議值 | 說明 |
|---|---|---|---|
| `OCR_REVIEW_DRAFTS` | `false` | `false` | `false`＝跳過 draft PR；`true`＝draft 也審查。只支援 Variables（用於 `if:`）。 |
| `OCR_FAIL_ON_SEVERITY` | `''`（關閉） | `critical` 或 `''` | Action 沒有內建此功能；本 workflow 另外解析 JSON artifact，達到門檻就讓 job 失敗。可用 Variables 或 Secrets（透過 job-level `env`）。 |

`OCR_FAIL_ON_SEVERITY` 的等級排序：`low < medium < high < critical`。大小寫不敏感；空白或未知 severity 視為最低。需要 `OCR_UPLOAD_ARTIFACTS` 不為 `false`。

> 舊的 `OCR_TASK_TIMEOUT` 不是本 workflow 的參數；Action 對應的是 `OCR_REVIEW_TASK_TIMEOUT`（input `review_task_timeout`）。前者可刪除。

### 4.7 無法用 Variable 控制的部分

以下直接寫在 workflow：

| 項目 | 目前值 | 備註 |
|---|---|---|
| 觸發事件 | `pull_request_target` + `opened/synchronize/reopened` | 讓 fork PR 也能取得 secrets。 |
| `permissions` | `contents: read`, `pull-requests: write` | `resolve_outdated: true` 需改 `contents: write`。 |
| 併發 | 同一 PR 新 run 會取消舊 run | 避免重複花費。 |
| Runner | `ubuntu-latest` | 需支援 Docker／Node。 |
| Job timeout | 30 分鐘 | 大型 PR 可調整。 |
| Action 版本 | commit SHA `b4f617a...`（v1.15.0） | 供應鏈安全；升級時換 SHA。 |

---

## 5. 建議設定組合

### 5.1 保守（目前預設，直接用）

- `OCR_EFFORT=medium`
- `OCR_CHECKPOINT_RANGE=true`
- `OCR_INCREMENTAL=true`
- `OCR_ROUTE_CATEGORIES=style,documentation`
- `OCR_FAIL_ON_SEVERITY=''`

### 5.2 節省 Go 額度

```text
OCR_EFFORT=low
OCR_CHECKPOINT_RANGE=true
OCR_REVIEW_CONCURRENCY=1
OCR_MAX_TOKENS_BUDGET=<依需求設定>
OCR_ROUTE_SEVERITY_BELOW=low
```

### 5.3 嚴格 gate（高嚴重度才擋 merge）

```text
OCR_FAIL_ON_SEVERITY=critical
OCR_RESOLVE_OUTDATED=report
```

之後要真正 resolve thread 時：

1. `OCR_RESOLVE_OUTDATED=true`
2. 把 workflow 的 `permissions.contents` 改為 `write`

---

## 6. 安全性

- **Fork PR**：`pull_request_target` 才會提供 secrets／variables。OCR 設計上只讀 diff，不執行 PR 程式碼。
- **不要在** checkout PR 內容後執行任何 PR 的腳本；否則 secrets 可能外洩。
- Action 以 commit SHA 釘住，避免 tag 被移動。
- API key 只放 Secrets；Variables 是明文。
- OpenCode Go 的用量是共用的（5 小時／每週／每月），`checkpoint_range` 與 `incremental` 是最直接的節省方式。

---

## 7. 疑難排解

| 症狀 | 可能原因 | 處理 |
|---|---|---|
| `401` | API key 錯誤、撤銷或複製不完整 | 重建 Secret。 |
| `403` | 免費模型在非 OpenCode client 使用，或 key 不屬於 Go workspace | 確認 Go 訂閱與 key 來源；改用付費模型。 |
| `400`／`404` | URL、模型 ID、`extra_body` 欄位不被支援 | 對照 `https://opencode.ai/inference/go/v1/models`；調整 `OCR_LLM_EXTRA_BODY`。 |
| 沒有留言 | 沒有發現，或模型回覆格式失敗 | 看 Actions log 與 artifact；必要時提高 `effort`。 |
| Severity gate 找不到 artifact | `OCR_UPLOAD_ARTIFACTS=false` 或 artifact 名稱不符 | 保持上傳開啟。 |
| 設定了 Variable 卻沒生效 | 名稱拼錯、建到 Secrets、或設成空字串 | 用 `gh variable list` 核對；空字串會落回預設。 |
| 想關閉某功能 | 設成空值 | 空值會被 `||` 換回預設；請明確設 `false`。 |
| Draft PR 沒跑 | `OCR_REVIEW_DRAFTS=false` | 設成 `true` 或把 PR 轉為 ready。 |

---

## 8. 本機 CLI 對應環境變數

在本機跑 `ocr` 時，變數名稱與 Action 不同（Action 會做映射）：

```bash
export OCR_LLM_URL="https://opencode.ai/inference/go/openai/v1/chat/completions"
export OCR_LLM_TOKEN="oc_sk_..."
export OCR_LLM_MODEL="subq-savant-1.4-free"
export OCR_USE_ANTHROPIC="false"
export OCR_LLM_TIMEOUT="300"
# 選用
export OCR_LLM_AUTH_HEADER="Authorization"
export OCR_LLM_EXTRA_HEADERS="x-opencode-session=ocr-local"
export OCR_LLM_PROTOCOL="openai"
```

安裝與執行：

```bash
npm install -g @alibaba-group/open-code-review
ocr config provider
ocr config model
ocr review --from main
```

---

## 9. 參考

- [OpenCodeReview](https://github.com/alibaba/open-code-review)
- [官方文件](https://open-codereview.ai/docs)
- [OpenCode Go](https://opencode.ai/docs/console/go)
- [OpenCode Inference API](https://opencode.ai/docs/console/api/inference)
- [OpenCode Harnesses／Base URLs](https://opencode.ai/docs/console/harnesses)
