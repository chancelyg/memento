# HTTP API

本文说明外部程序可调用的接口、所需密钥和错误处理。浏览器后台使用管理员会话，不在本文范围，见[设计约束](design.md#访问身份)。

密钥在「后台管理 → API-KEY」中生成，可以有多把，每把有名称和有效期（30、90、180 天或不过期）。密钥以 `memento_` 开头，只在生成时显示一次；不能修改，要更换就新建一把、改好工具后删除旧的。过期或删除的密钥立即失效。

以下路径相对于站点地址。公开读取无需认证；其他请求把密钥放在 `X-API-Key` 请求头里。不要放进 URL、命令行历史或调试日志。

每把密钥都可以调用下表全部接口。给每个工具单独生成一把，方便单独停用。

| 接口 | 可以做什么 |
| --- | --- |
| 收藏 | [创建、修改和删除收藏](#收藏)，更换海报 |
| 片语 | [发布、查询、修改和删除片语](#片语) |
| 日记 | [查询日记](#日记只读) |
| 留言 | [查看、审核和回复](#留言) |
| `POST /api/refresh` | [刷新内容](writing.md#发布) |
| `GET` 或 `PUT /api/settings/site` | 读取或部分更新 name、welcome、slogan、contact、icon；contact 为网址或邮箱 |
| 图标和首页照片 | [上传和删除](#图标和首页照片) |

site 不能修改私人资料。icon 必须是与站点同源的地址，上传图标时会自动设置。

## 请求和响应

JSON 请求使用 `Content-Type: application/json`。成功时取 `data`，失败时看 HTTP 状态码和 `error`。例如，无需认证的 `GET /api/health` 返回：

```json
{"success":true,"data":{"status":"ok"}}
```

图片直接返回二进制，删除成功返回 204 空响应。列表默认 `page=1&per_page=24`，每页最多 100 条。列表的 data 包含 items、total、page 和 per_page。

## 收藏

### 先查，再写

```http
GET /api/favorites?type=book&q=Walden
```

`type` 支持 book、movie 和 game，也接受图书、电影、游戏。搜索到同名作品时先核对版本。服务端不会自动去重或按名称覆盖。

已经存在的条目用 `GET /api/favorites/{id}` 查看，海报在 `GET /api/favorites/{id}/image`。这两个读取接口也公开。条目里的 `image_url` 带版本参数，条目更新后地址随之变化，可以长期缓存。

### 创建一项收藏

带上密钥，向 `POST /api/favorites` 发送：

```json
{
  "type": "book",
  "name": "Walden",
  "author": "Henry David Thoreau",
  "image_url": "https://example.org/walden.jpg"
}
```

示例地址需要换成实际的公网图片。离线时把 `image_url` 换成 `image_base64`，两者只能提供一个。海报上限 10 MiB，收藏请求上限 20 MiB。成功返回 201 和新条目。

可以同时给出 `url`、`aka`、`genres`、`release_date`、`summary`、`rating` 和 `sort_date`。评分范围 0 到 10，`sort_date` 是收藏日期，格式 YYYY-MM-DD，决定排列顺序，默认取站点时区的当天。来源链接限 HTTP(S)。

### 更新与删除

`PUT /api/favorites/{id}` 只修改传入字段。例如只发 `{"rating":9}` 不会换海报或改变收藏日期。可空字段可以用 null 清除，发 `{"image_base64":null}` 会删除海报；名称、类型和收藏日期不能这样清空。

作者、导演、发行商等专属字段会并入 `extra`。也可以直接传这个对象；同名时显式 extra 优先。更新只合并第一层，空对象不会清空原值，键值 null 不表示删除键。

单独换图用 `POST /api/favorites/{id}/image`，发送原始字节或 multipart 的 image 字段。确认不再需要时，`DELETE /api/favorites/{id}` 会直接删除记录。

`GET /api/auth/verify` 用于检查密钥是否有效，不是通用登录检查。

## 片语

全部需要密钥，返回内容包括「仅自己可见」的片语。

向 `POST /api/phrases` 发送：

```json
{
  "body": "摘录的正文，保留换行。",
  "source": "《瓦尔登湖》梭罗",
  "private": false,
  "created_at": "2026-01-02T15:04:05+08:00"
}
```

只有 `body` 必填，Markdown，最多 5000 字，接口返回原文。`source` 最多 500 字，其中的网址显示为链接。`private` 为 true 时仅自己可见，默认公开。`created_at` 用于导入旧内容，须带时区，默认取当前时间，之后不能修改。成功返回 201 和新条目，包含 id、body、source、private、created_at 和 updated_at，时间为 UTC。

正文与已有片语完全相同时返回 409，`data` 是已有的那一条，所以重复提交不会产生两条。

| 接口 | 结果 |
| --- | --- |
| `GET /api/phrases?q=关键词` | 按创建时间倒序，关键词匹配正文和来源，可省略 |
| `GET /api/phrases/{id}` | 一条片语 |
| `PUT /api/phrases/{id}` | 只修改传入的 body、source、private；只改 private 时 updated_at 不变 |
| `DELETE /api/phrases/{id}` | 直接删除，不能恢复，返回 204 |

## 留言

需要密钥。查看待审核的留言：

```http
GET /api/comments?status=pending
```

`status` 可为 pending 或 approved，不传则两者都返回；`slug` 只看一篇文章。按 ID 倒序，标记为垃圾的不列出，只在后台可见。每条包含 id、slug、article_title、parent、author、site、body、status、owner 和 created_at：parent 是所回复留言的 ID，没有则为 null；site 是访客填写的联系站点，没有则为空；owner 表示站长所写；文章已不存在时 article_title 为空。受保护文章的留言同样返回。访客邮箱只在后台显示，接口不返回。

只想知道有没有新留言时，`GET /api/comments/pending` 返回待审核数 pending 和最新 ID latest_id。

### 审核

`PUT /api/comments/{id}` 发送 `{"status":"approved"}` 通过，`rejected` 标记为垃圾，`pending` 退回待审核。

### 以站长身份留言

向 `POST /api/comments` 发送：

```json
{"slug":"walden-notes","parent":12,"body":"谢谢指正，已经改了。"}
```

省略 `parent` 就是直接在文章下留言；要回复的留言必须属于同一篇文章且已通过，否则返回 400，所以回复待审核的留言前先通过它。正文最多 3000 字符，署名取后台的显示名称，提交后直接公开。成功返回 201 和新留言的 id、status。文章不存在返回 404，一分钟内在同一篇文章重复提交相同正文返回 429。

## 图标和首页照片

需要密钥。请求体直接放 PNG 或 JPEG 的原始字节，最大 10 MiB、2000 万像素。

| 接口 | 结果 |
| --- | --- |
| `PUT /api/settings/icon` | 裁成边长不超过 256px 的方形 PNG 并设为站点图标，返回新地址 icon |
| `DELETE /api/settings/icon` | 删除上传的图标，返回当前 icon |
| `PUT /api/settings/banner` | 替换首页照片，返回 204 |
| `DELETE /api/settings/banner` | 删除首页照片，返回 204 |

上传会直接覆盖原图，删除后不能恢复。当前图片公开在 `/media/icon.png` 和 `/media/home.jpg`，没有时返回 404。

## 日记只读

需要密钥。例如，查找一月里写到“散步”的记录：

```http
GET /api/diaries?start_date=2026-01-01&end_date=2026-01-31&q=散步&sort=asc
```

日期用 YYYY-MM-DD，包含首尾两天，可以只传一端。默认按日期和 ID 倒序。关键词按字面子串匹配，ASCII 字母不区分大小写。列表中的正文是完整的，不是摘要。

`GET /api/diaries/{id}` 返回 id、content、create_date、created_at、updated_at 和 version。日期可能重复，请用 ID 标识记录。已删除记录不计入总数，详情返回 404。外部 API 没有日记写入、恢复或清除接口。

## API 不提供的操作

写日记、修改其余站点资料和运行配置、管理 API 密钥和登录信息只能在网页后台完成，需要[管理员会话](design.md#登录与会话)，任何密钥都不授予这些权限。反过来，即使浏览器已登录，程序访问受限的 `/api/` 接口仍然需要对应的密钥。

## 出错之后

| 状态 | 处理方式 |
| --- | --- |
| 400 | 核对字段、图片格式、日期范围和分页参数。图片被拒时 error 写明原因。 |
| 401、403 | 核对密钥是否已过期或被删除，不换用管理员密码。 |
| 404、405 | 分别检查目标是否存在、该路径是否接受请求方法。 |
| 409 | 创建或修改片语时表示正文重复。刷新内容时表示刷新失败，`error` 给出出错的文件和原因，网站仍是上一版。修正后再刷新。 |
| 413 | 图片超过大小上限。 |
| 429 | 等待限速窗口过去。 |

如果写入后连接断开，先查询结果再决定是否重试。重复 POST 可能创建两条记录，片语除外。
