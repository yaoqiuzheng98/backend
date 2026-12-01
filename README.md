# xhs-pool backend

小红书账号池后端：Go 1.26 + Gin + MongoDB 7。

当前已实现：

- `GET /api/health`：服务 + MongoDB 健康检查
- `GET /api/meta`：赛道、受众、城市等级、状态枚举
- `GET /api/avatars/:id`：账号头像二进制（公开读取）
- `GET /api/accounts`：账号池列表（分页、关键词、状态筛选）
- `POST /api/accounts/search`：按小红书号搜索用户，返回候选
- `POST /api/accounts/import`：选择候选导入，写入 `accounts` 集合
- `GET /api/announcements`：通告列表（分页、关键词）
- `POST /api/announcements/import`：导入通告文本/链接，写入 `announcements` 集合

微信登录、账号详情、编辑/归档、同步、日程等接口待接入。
**当前接口未鉴权，只允许本机/内网使用，不要直接暴露公网。**

## 目录

```text
backend/
├── main.go
├── config.example.toml
├── go.mod
└── internal/
    ├── account/              # 账号模型、Mongo 存储、搜索/导入服务
    └── platform/
        ├── config/           # TOML 配置
        ├── db/               # Mongo 连接 + 索引
        ├── httpserver/       # Gin 路由、统一信封
        └── redbook/          # 调用逆向 API 的客户端
```

## 本地运行

```bash
cd backend
cp config.example.toml config.toml

# 本机没有 MongoDB 时：
docker run -d --name xhs-mongo -p 27017:27017 mongo:7
# 27017 被占用时改用 27018，并同步修改 config.toml 的 mongo.uri

go run . -config config.toml
```

验证：

```bash
curl -s http://127.0.0.1:8080/api/health
curl -s http://127.0.0.1:8080/api/meta
```

## 账号列表

```bash
curl -s 'http://127.0.0.1:8080/api/accounts?page=1&page_size=20&keyword=847449374'
```

返回：

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "items": [
      {
        "id": "...",
        "red_id": "847449374",
        "user_id": "5d35112f000000001203b85e",
        "name": "Miss.心想事橙",
        "avatar": "https://...",
        "fans": 857,
        "note_count": 582,
        "status": "active",
        "source": "import",
        "last_synced_at": "...",
        "created_at": "...",
        "updated_at": "..."
      }
    ],
    "total": 1,
    "page": 1,
    "page_size": 20
  }
}
```

- `page` 默认 1，`page_size` 默认 20、最大 50。
- 默认排除 `archived`；需要查归档时传 `status=archived`。
- `keyword` 模糊匹配昵称和 `red_id`。
- 列表按 `updated_at` 倒序。

## 账号搜索

```bash
curl -s -X POST http://127.0.0.1:8080/api/accounts/search \
  -H 'Content-Type: application/json' \
  -d '{"red_id":"847449374"}'
```

返回：

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "red_id": "847449374",
    "total": 2,
    "items": [
      {
        "user_id": "5d35112f000000001203b85e",
        "red_id": "847449374",
        "name": "Miss.心想事橙",
        "avatar": "https://...",
        "fans": 857,
        "note_count": 582,
        "exact": true
      }
    ]
  }
}
```

说明：

- `red_id` 必填，长度为 1–64。
- 返回结果按“精确匹配优先、粉丝数降序”排序。
- 不返回 `xsec_token`，token 只留在后端。
- 搜索失败（逆向 API 不可用、session 过期）返回 HTTP 502。

## 导入账号

选择搜索结果里的 `user_id`，连同 `red_id` 一起提交：

```bash
curl -s -X POST http://127.0.0.1:8080/api/accounts/import \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"5d35112f000000001203b85e","red_id":"847449374"}'
```

返回：

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "id": "6b0958afc55fb9ca49535ead",
    "red_id": "847449374",
    "user_id": "5d35112f000000001203b85e",
    "name": "Miss.心想事橙",
    "avatar": "https://...",
    "fans": 857,
    "note_count": 582,
    "status": "active",
    "source": "import",
    "last_synced_at": "2026-11-27T10:17:19Z",
    "created_at": "2026-11-27T10:17:19Z",
    "updated_at": "2026-11-27T10:17:19Z"
  }
}
```

说明：

- 导入时会重新搜索，使用最新昵称、粉丝数、头像和 `xsec_token`，不信任客户端快照。
- `user_id` 必须是搜索结果里的 24 位十六进制 ID。
- 重复导入返回 HTTP 409：

```json
{
  "code": 1,
  "msg": "账号已导入",
  "data": { "account_id": "..." }
}
```

- 搜索结果里找不到该 `user_id` 返回 HTTP 404。
- `xsec_token` 会写入数据库，但不会出现在任何 API 响应里。
- 导入时会下载小红书头像（≤2MB，校验 `image/*`），存入 `avatars` 集合；账号 `avatar` 返回 `/api/avatars/<id>`。
- 头像下载失败不阻断导入，`avatar` 回退为小红书 CDN URL。

## accounts 集合

```text
accounts {
  _id,
  red_id, user_id, name, avatar,
  avatar_file_id, avatar_source_url, avatar_content_type,
  avatar_size, avatar_updated_at,
  fans, note_count, category, audience, city_tier, tags, note,
  xsec_token, xsec_source, token_updated_at,
  status, source, last_synced_at, created_at, updated_at
}

avatars {
  _id, source_url, content_type, size, data(binary), created_at
}
```

索引：

- `red_id` 唯一
- `user_id` 唯一
- `updated_at` 倒序
- `(status, category)` 复合

## 通告列表

```bash
curl -s 'http://127.0.0.1:8080/api/announcements?page=1&page_size=20'
```

返回：

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "items": [
      {
        "id": "...",
        "title": "美妆品牌招募",
        "content": "要求：女性向，粉丝 1w 以上",
        "brand": "某品牌",
        "product": "面霜",
        "category": "美妆",
        "audience": "女性向",
        "city_tier": "一线城市",
        "fans_min": 10000,
        "fans_max": 50000,
        "content_format": "图文",
        "budget": "5000-10000",
        "deadline": "12月31日",
        "contact": "微信 abc",
        "summary": "招募一线城市美妆博主",
        "tags": ["美妆", "面霜"],
        "link": "https://...",
        "source": "link",
        "status": "active",
        "extraction_status": "ok",
        "llm_model": "deepseek-flash",
        "extracted_at": "...",
        "created_at": "...",
        "updated_at": "..."
      }
    ],
    "total": 1,
    "page": 1,
    "page_size": 20
  }
}
```

- 默认按 `created_at` 倒序。
- `keyword` 模糊匹配标题、内容、品牌。
- `page_size` 默认 20、最大 50。

## 导入通告

```bash
curl -s -X POST http://127.0.0.1:8080/api/announcements/import \
  -H 'Content-Type: application/json' \
  -d '{
    "content": "美妆品牌招募\n要求：女性向，粉丝 1w 以上\n报名：https://example.com/note/1"
  }'
```

字段：

| 字段 | 说明 |
|---|---|
| `content` | 必填，通告正文 |
| `title` | DeepSeek 提取的标题；LLM 未返回/失败时用正文第一行兜底 |
| `brand` | DeepSeek 提取；可选 |
| `link` | 后端自动从正文提取；API 也接受显式传入 |

- 小程序导入只提供一个文本输入框，只传 `content`。
- 正文上限 20000 字，链接上限 500 字。
- 只有链接时标题为“通告链接”，正文记为链接。
- 返回导入后的通告对象。

### DeepSeek 抽取

请求固定带：

```json
{
  "model": "deepseek-flash",
  "thinking": { "type": "disabled" },
  "reasoning_effort": "low",
  "stream": false,
  "response_format": { "type": "json_object" },
  "max_tokens": 4096
}
```

导入时会调用 DeepSeek 从正文中抽取：

```text
title, brand, product, category, audience, city_tier,
fans_min, fans_max, content_format, budget, deadline,
contact, summary, tags[], link
```

行为：

| 情况 | `extraction_status` | 说明 |
|---|---|---|
| 配置了 `deepseek.api_key` 且调用成功 | `ok` | 结构化字段写入，`llm_model`/`extracted_at` 有值 |
| 配置了 key 但调用失败 | `failed` | 原始文本仍保存，字段为空，日志记录错误 |
| 没配置 key | `skipped` | 原始文本正常保存，不调用 LLM |

不配置 key 也能导入，只是不会有结构化字段。

## announcements 集合

```text
announcements {
  _id, title, content, brand, product, category, audience, city_tier,
  fans_min, fans_max, content_format, budget, deadline, contact,
  summary, tags[], link, source[text/link], status,
  extraction_status[ok/failed/skipped], llm_model, extracted_at,
  created_at, updated_at
}
```

索引：`created_at` 倒序。

## 配置

`config.toml` 不入库，样例见 `config.example.toml`。

| 配置 | 说明 |
|---|---|
| `server.addr` | 监听地址，默认 `:8080` |
| `server.base_path` | API 前缀，默认 `/api` |
| `mongo.uri` | MongoDB 地址 |
| `mongo.database` | 库名，默认 `xhs_pool` |
| `session.ttl_hours` | 小程序登录 token 有效期 |
| `redbook.base_url` | 逆向 API 地址，默认 `http://127.0.0.1:18080` |
| `redbook.auth_user/pass` | 逆向 API Basic Auth |
| `deepseek.api_key` | DeepSeek API Key；空则跳过抽取 |
| `deepseek.base_url` | 默认 `https://api.deepseek.com` |
| `deepseek.model` | 默认 `deepseek-flash` |
| `deepseek.thinking` | `enabled` / `disabled`，默认 `disabled` |
| `deepseek.reasoning_effort` | `low` / `high` / `max`，默认 `low` |
| `deepseek.timeout_seconds` | 默认 60 |
| `wechat.appid/secret` | 小程序登录用，后续接入 |

## 验证命令

```bash
go build ./...
go vet ./...
go test ./internal/...
gofmt -l .
```
