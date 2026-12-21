# HTTP API

本文说明外部程序可调用的接口、所需密钥和错误处理。浏览器后台使用管理员会话，不在本文范围，见[设计约束](design.md#访问身份)。

密钥在「后台管理 → API 密钥」中生成，可以有多把，每把有名称和有效期（30、90、180 天或不过期）。密钥以 `memento_` 开头，只在生成时显示一次；不能修改，要更换就新建一把、改好工具后删除旧的。过期或删除的密钥立即失效。

以下路径相对于站点地址。公开读取无需认证；其他请求把密钥放在 `X-API-Key` 请求头里。不要放进 URL、命令行历史或调试日志。

每把密钥都可以调用下表全部接口。给每个工具单独生成一把，方便单独停用。

| 接口 | 可以做什么 |
| --- | --- |
| 收藏 | [创建、修改和删除收藏](#收藏)，更换海报 |
| 日记 | [查询日记](#日记只读) |
| `GET /api/comments/pending` | 返回待审核数 pending 和最新 ID latest_id |
| `POST /api/refresh` | [刷新内容](../README.md#刷新后仍然是旧文章) |
| `GET` 或 `PUT /api/settings/site` | 读取或部分更新 name、welcome、slogan、contact、icon；contact 为网址或邮箱 |

site 不能修改私人资料。icon 必须是与站点同源的地址。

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

`PUT /api/favorites/{id}` 只修改传入字段。例如只发 `{"rating":9}` 不会换海报或改变收藏日期。可空字段可以用 null 清除，但名称、类型、海报和收藏日期不能这样清空。

作者、导演、发行商等专属字段会并入 `extra`。也可以直接传这个对象；同名时显式 extra 优先。更新只合并第一层，空对象不会清空原值，键值 null 不表示删除键。

单独换图用 `POST /api/favorites/{id}/image`，发送原始字节或 multipart 的 image 字段。确认不再需要时，`DELETE /api/favorites/{id}` 会直接删除记录。

`GET /api/auth/verify` 用于检查密钥是否有效，不是通用登录检查。

## 日记只读

需要密钥。例如，查找一月里写到“散步”的记录：

```http
GET /api/diaries?start_date=2026-01-01&end_date=2026-01-31&q=散步&sort=asc
```

日期用 YYYY-MM-DD，包含首尾两天，可以只传一端。默认按日期和 ID 倒序。关键词按字面子串匹配，ASCII 字母不区分大小写。列表中的正文是完整的，不是摘要。

`GET /api/diaries/{id}` 返回 id、content、create_date、created_at、updated_at 和 version。日期可能重复，请用 ID 标识记录。已删除记录不计入总数，详情返回 404。外部 API 没有日记写入、恢复或清除接口。

## API 不提供的操作

回复留言、写日记和更换首页照片只能在网页后台完成，需要[管理员会话](design.md#登录与会话)，任何密钥都不授予这些权限。反过来，即使浏览器已登录，程序访问受限的 `/api/` 接口仍然需要对应的密钥。

## 出错之后

| 状态 | 处理方式 |
| --- | --- |
| 400 | 核对字段、图片格式、日期范围和分页参数。 |
| 401、403 | 核对密钥是否已过期或被删除，不换用管理员密码。 |
| 404、405 | 分别检查目标是否存在、该路径是否接受请求方法。 |
| 409 | 刷新失败，`error` 给出出错的文件和原因，网站仍是上一版。修正后再刷新。 |
| 429 | 等待限速窗口过去。 |

如果写入后连接断开，先查询结果再决定是否重试。重复 POST 可能创建两条记录。
