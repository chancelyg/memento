# Memento

[![CI](https://github.com/chancelyg/memento/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/chancelyg/memento/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8?logo=go&logoColor=white)](go.mod)

Memento 是一个自托管的个人网站。你可以用 Markdown 发布文章，向读者展示喜欢的电影、书和游戏，也可以登录同一个站点，写下只给自己看的日记。

站点只有一位管理员，访客无需注册。**一个 Go 可执行文件和一个数据目录就能运行站点**。页面模板、样式和脚本随程序发布，SQLite 保存站点数据和最近一次成功发布的内容。即使断开外网，已有站点仍能重启、阅读和管理。

[快速预览](#快速预览) · [在本机运行](#在本机运行) · [写作与发布](#写作与发布) · [部署与备份](#部署与备份) · [接入外部工具](#接入外部工具) · [开发与贡献](#开发与贡献)

## 主要功能

| 功能 | 用法 |
| --- | --- |
| 写作与发布 | 用本地编辑器写长文、短文和参考资料。从本地目录发布，或通过 Git 仓库推送更新。 |
| 阅读与检索 | 通过章节目录浏览长文，按 `Ctrl+K` 或 `⌘+K` 搜索标题和正文，再按类型或分类筛选。读者也可以订阅 RSS。 |
| 收藏墙 | 用海报展示电影、图书和游戏，记录评分、发行信息和来源链接。 |
| 留言与回复 | 访客留言经审核后公开，回复可以跳回原留言查看上下文。 |
| 私人日记 | 不选日期时从最晚一篇的次日续写，也可以指定日期。保存时若当天已有日记，会提示换一天，不会覆盖原文。未写完的草稿保存在当前浏览器。 |
| HTTP API | 为每个工具生成一把可设有效期的密钥，例如让读书工具添加收藏、让助手审核和回复留言，或让发布脚本刷新文章。日记接口只读。 |

各功能的详细行为见[产品说明](docs/product.md)。

## 快速预览

只想看看页面？准备好 Git 和 [Go 1.27.5 或更新的兼容版本](go.mod)，在终端运行：

```bash
git clone https://github.com/chancelyg/memento.git
cd memento
MEMENTO_TEST_PREVIEW=yes go test ./internal/app -run '^TestPreview$' -count=1 -timeout=0
```

打开 [示例站点](http://127.0.0.1:28467/)，按 `Ctrl+C` 停止。预览使用临时数据，不读取你的个人数据目录。

## 在本机运行

### 1. 构建程序

按上面的命令克隆仓库并进入 `memento` 目录，然后执行：

```bash
CGO_ENABLED=0 go build -trimpath -o memento ./cmd/memento
```

首次构建需要下载尚未缓存的 Go 依赖。无需安装 Node.js 或单独运行数据库服务。

### 2. 启动

```bash
./memento
```

首次启动会在 `./data` 建立新站，并在终端打印一次管理员账号 `admin` 和随机初始密码。打开 [登录页](http://127.0.0.1:23457/login) 登录，按提示设置新密码。新站没有示例内容。

### 3. 配置

只有两个环境变量，都可以写在运行目录的 `.env` 里，系统环境变量优先：

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `MEMENTO_DATA` | `data` | 数据目录，保存 `memento.db` 和本地文章 |
| `MEMENTO_LISTEN` | `127.0.0.1:23457` | 监听地址，例如 `0.0.0.0:23457` |

其余设置都在后台：

- **账户设置**：公开资料，显示名称用作留言署名。
- **后台管理**：左侧按用途分组。
  - 日常：留言审核、收藏。
  - 网站：基本信息（站点资料、站点地址、时区）、外观（站点图标、首页横幅、代码风格）、导航（显示哪些入口及顺序）。
  - 内容：发布（刷新、Git 内容仓库、仓库只读密钥、Webhook、PlantUML 服务）。
  - 集成：API 密钥，可以有多把，有效期 30、90、180 天或不过期，新密钥只显示一次，请存入密码管理器；访问统计。
  - 安全：登录，包括密码、登录名、两步验证（TOTP，可选）和登录有效天数。

站点地址可以留空，此时 RSS、站点地图、canonical 等绝对链接按访问地址生成。站点能从多个域名访问时，应填写主域名，并在反向代理里把其他域名 301 到主域名，避免搜索引擎把它们当成重复内容。

带入已有数据时，把 `memento.db` 放进数据目录即可。启动时会检查完整性和外键，不通过就报错退出，不会改动原文件。旧版本的库会先另存副本再[升级表结构](#升级)；比程序新的库拒绝打开。

## 写作与发布

### 第一篇文章

默认使用本地目录。保持服务运行，在仓库根目录另开一个终端，创建长文目录：

```bash
mkdir -p data/content/posts
```

新建 `data/content/posts/初夏.md`，写入：

```markdown
---
title: 初夏
slug: early-summer
date: 2026-06-12
---

傍晚绕湖走了一圈，天还没黑。
```

保存后，在「后台管理 → 发布」里点「刷新内容」，然后打开 [《初夏》](http://127.0.0.1:23457/p/early-summer)。以后修改 Markdown 也要刷新，重启只会加载上次发布的版本。

**发布后请保留 `slug`**。它决定文章地址，也关联留言和图片。标题和文件名可以自由修改，文章在长文、短文之间移动也不影响地址。

### 文件放在哪里

本地模式以数据目录下的 `content/` 为根。[Git 模式](#用-git-仓库发布)直接以仓库根目录为起点，不要再套一层 content。

```text
posts/初夏.md
posts/.assets/lake.jpg
notes/读书摘记.md
refs/常用命令.md
pages/关于.md
```

四个目录分别放长文、短文、参考和独立页面。`.md` 文件直接放在目录中，文件名随意，用分类而不是子目录分组。「关于」入口指向 slug 为 `about` 的公开页面，和后台的个人资料无关。

图片按 Markdown 的习惯写相对路径：`posts/初夏.md` 里的 `![傍晚的湖面](.assets/lake.jpg)` 指向 `posts/.assets/lake.jpg`，用 Typora、Obsidian 等编辑器插入的图片无需改动即可发布。网站只提供正文和封面实际引用的图片。以 `/` 开头的地址按站内链接原样输出，不检查是否存在。

外站 HTTPS 图片在公开文章中会显示为链接，想直接显示就把图片存到本地。受保护文章只能使用本地图片。正文支持 GFM 表格、列表和围栏代码，不执行原始 HTML。

`` ```plantuml `` 或 `` ```puml `` 代码块默认按代码显示。在「后台管理 → 发布」填写 PlantUML 服务地址（如 `https://www.plantuml.com/plantuml` 或自建服务）后，每次刷新会把公开文章里的这类代码块交给该服务转成 SVG，随文章一起发布；服务不可用或图有语法错误时，这一块仍显示代码，不影响刷新。已转换过的图会复用，重启不需要联网。受密码保护的文章不会发给 PlantUML 服务。

### 文章头字段

文章头只认下表中的字段，拼错或多出的字段会让刷新失败并指出文件，避免把写错的 `password_hash` 或 `draft` 当成公开文章发布。

| 字段 | 作用 |
| --- | --- |
| `title`、`slug`、`date` | 必填。标题；地址 `/p/<slug>`；日期，格式 YYYY-MM-DD |
| `categories` | 分类，例如 `[生活]`。第一个分类用于列表显示和参考资料分组 |
| `summary` | 摘要，留空时从正文第一段提取 |
| `update_date` | 更新日期，格式同 date |
| `pinned: true` | 置顶 |
| `column: true` | 进入专栏，和置顶不同 |
| `default: true` | 参考资料排在组内前面 |
| `cover: .assets/lake.jpg` | 封面，相对路径或 HTTPS 地址 |
| `copy_markdown: true` | 允许读者获取正文的 Markdown 源码，不含文章头 |
| `draft: true` | 不发布 |
| `password_hash` | 凭密码阅读 |

草稿不会出现在网站上，但提交到 Git 的文件仍然保存在仓库和历史记录里。

想让少数读者凭密码阅读，在私有终端运行 `./memento hash-password`，把输出的 bcrypt 哈希写进 `password_hash`，不要填写明文密码。标题在解锁页仍然可见；正文、评论、图片和原文都需要解锁，许可八小时有效。管理员登录后可直接阅读。

更换旧站时，旧地址的跳转交给 Nginx，例如 `rewrite ^/(tech|life)/(article|note)/([^/]+)$ /p/$3 permanent;`，程序本身不保存别名。

### 首页照片

在后台上传 JPEG 或 PNG 即可设置首页照片。程序会重新编码图片并存入数据库，去掉定位等 EXIF 信息。建议选主体在中间偏下的横幅照片，宽度至少 2080px。上传限制为 10 MiB、两千万像素。没有照片时首页只显示文字。

站点图标在「后台管理 → 外观」上传，接受 PNG 或 JPEG，居中裁成正方形并缩到 256px，同样存在数据库里。

### 刷新后仍然是旧文章

刷新会校验整份内容。即使只改了一篇，另一篇的图片丢失也会导致整次刷新失败，网站会继续显示上一次成功发布的版本。后台刷新失败时会直接显示出错的文件和原因；Webhook 触发的刷新在后台进行，失败原因写入服务日志。常见原因：

1. 标题、slug、日期是否齐全？日期应为 YYYY-MM-DD，slug 在四个目录中都必须唯一。
2. 图片的相对路径是否从文章所在目录算起？文件名大小写是否一致？
3. 文章头是否有表外字段？单篇是否超过 4 MiB，单个文件是否超过 10 MiB？
4. 是否把最后一篇也设成了草稿？已有文章时，程序会拒绝用空索引替换整个站点。

运行中用后台刷新。停服时可以执行 `./memento refresh`。不要在服务运行时另开一个刷新进程，它无法替换当前进程的内存索引。

## 部署与备份

下面用一台 Linux 主机部署一个站点。Nginx 对外提供 HTTPS，Memento 只监听本机的 `127.0.0.1:23457`。同一份数据只运行一个实例。

[systemd 示例](deploy/memento.service)约定服务账号为 `memento`，程序在 `/usr/local/bin/memento`，数据在 `/var/lib/memento`。下文的命令都以服务账号执行。

### 首次启动

从 [Releases](https://github.com/chancelyg/memento/releases) 下载对应系统和架构的压缩包，用同一页的 `checksums.txt` 校验后安装。提供 Linux（amd64、arm64、armv7、386、riscv64、loong64）、macOS、Windows 和 FreeBSD 版本，压缩包里附带 systemd 与 Nginx 示例：

```bash
sha256sum -c --ignore-missing memento_*_checksums.txt
tar xzf memento_*_linux_amd64.tar.gz
sudo install -m 0755 memento_*_linux_amd64/memento /usr/local/bin/memento
memento version
```

准备好服务账号，安装 systemd 服务后启动：

```bash
sudo systemctl enable --now memento
sudo journalctl -u memento | grep -A1 Administrator
```

日志里有管理员账号和随机初始密码，首次登录后必须修改。之后在「后台管理 → 基本信息」里填写站点地址，例如 `https://www.example.org`。

### 接入 Nginx

将[反代配置](deploy/nginx/memento.conf)放在 Nginx 的 http 上下文。替换域名和证书路径，核对上游地址。保留 Host（含端口）、Origin 和 X-Forwarded-Proto，不缓存或重试写请求。登录时会核对 Origin 与 Host 是否一致。登录、文章解锁和留言都需要限速。

日志可能包含日记的搜索词。示例关闭了访问日志，外层代理也不要记录完整请求地址、认证头或请求体。

启动后从 HTTPS 入口检查：

- `GET /api/health` 返回 200，未登录时 `GET /private/diaries` 返回 401。
- 首页正常但登录返回 403，检查反代是否原样转发了 Host，尤其是非默认端口。
- 小图能上传而大图返回 413，检查反代的请求大小限制。首页照片和图标允许 10 MiB，收藏请求允许 20 MiB。

### 升级

停服务，按上文换上新版程序，再启动。程序打开数据库时自动升级表结构：先在数据目录另存一份 `memento.db.v<旧版本>-<时间>.bak`，再在一个事务里迁移，失败则保持原样。旧程序拒绝打开升级过的数据库，回到旧版本时要同时换回这份备份。

从表结构版本 1 升级时，原先按用途生成的 API 密钥全部作废。升级后在「后台管理 → API 密钥」重新生成，再更新外部工具的配置。

从 2.0.0 或更早的版本升级后，仍然有效的 API 密钥会自动获得审核留言、以站长身份留言、更换图标和首页照片的权限。升级前先删除交给不完全信任的工具的密钥。使用 Nginx 时，按[反代配置](deploy/nginx/memento.conf)更新 `/settings/banner` 和 `/settings/icon` 的请求大小限制，否则超过 64 KB 的图片会被拒绝。

使用 Git 仓库时，首页「最近写的」按每个文件最后一次提交的时间排序，所以程序会拉取完整历史；旧版本留下的浅克隆缓存在第一次刷新时补齐历史，会比平时慢。

### 用 Git 仓库发布

使用本地目录可以跳过这一步。改用 Git 后，刷新会拉取远端分支，**不会把本地文章推到远端**。先确认仓库已有完整的文章和附件。服务器需要安装 Git。

在「后台管理 → 发布」填写仓库地址和分支。地址支持三种写法，不能在地址里写用户名或令牌：

| 写法 | 例子 | 适用 |
| --- | --- | --- |
| HTTPS | `https://github.com/owner/notes.git` | 公开仓库 |
| SSH | `git@github.com:owner/notes.git` | 私有仓库 |
| SSH（带端口） | `ssh://git@git.example.org:2222/owner/notes.git` | 自建服务 |

私有仓库用 SSH 地址，并在同一页的「仓库只读密钥」里点「生成密钥」。密钥只能在这里生成或重新生成，不能粘贴；页面只显示公钥，把它添加为仓库的只读部署密钥（GitHub：Settings → Deploy keys，不勾选写权限）。私钥保存在数据库里，与其他配置一样需要保护数据库。首次连接会把对方的主机指纹记到数据目录的 `known_hosts`，之后指纹变化会拒绝连接；担心首次连接被冒充时，可以先把核验过的指纹写进这个文件。没有设置部署密钥时，使用服务账号自己的 SSH 配置。

更换仓库会生成新的 Webhook 密钥，只显示一次；也可以单独重新生成。把密钥配置到 GitHub 的 Push Webhook，选择 JSON 格式，地址为站点地址加 `/hooks/github`。程序按 GitHub 的签名头和事件头校验，并核对推送的仓库名与地址的最后两段一致。GitHub 保存 Webhook 后会先发一次 ping，签名正确时卡片显示「已连接」和最近收到的时间；重新生成密钥或更换仓库后回到「未连接」，等下一次投递。

启动后先在后台手动刷新，再用一次推送验证自动发布。Webhook 收到推送后立即返回 202，在后台拉取和发布。手动刷新正常而自动更新失败时，检查 Webhook 的签名、仓库、分支，以及推送的提交是否仍是远端分支头。程序不轮询，修正后可以手动刷新。

### 备份和恢复

**备份数据库，也备份文章源。** 数据库只有日记、收藏、留言、首页照片、站点图标和配置，体积随这些数据增长。已发布的文章在数据目录的 `site/` 下，断网也能重启；它可以从内容目录或私有仓库重新刷新得到，不必单独备份。另存内容目录或私有仓库，以及部署配置。

数据库没有加密。数据目录权限应为 0700，数据库为 0600。备份、WAL、SHM 和 Git 对象同样需要保密。

恢复演练：

1. 暂停写入，用 SQLite backup API 制作一致副本。运行中只复制主库可能漏掉 WAL 中的新记录。
2. 将副本放入隔离目录。核对 `PRAGMA integrity_check` 为 ok，`PRAGMA foreign_key_check` 无结果。
3. 用独立的 `MEMENTO_DATA` 和回环端口 `MEMENTO_LISTEN` 启动演练副本，使用与备份匹配的程序，不连接生产 Webhook。
4. 核对登录、文章、图片、日记和收藏。正式回退前先停写，另存故障现场及备份之后的新增数据。

忘记密码或丢失验证器时，停服备份后以服务账号执行：

```bash
MEMENTO_DATA=/var/lib/memento memento reset-admin
```

它会生成新的随机密码并关闭两步验证，清除所有会话，下次登录必须改密码。API 密钥保持不变。

## 接入外部工具

外部程序用后台生成的 API 密钥调用 `/api/`，例如添加收藏、审核和回复留言、只读查询日记或触发刷新。接口、字段和错误处理见 [HTTP API](docs/api.md)。

## 开发与贡献

本地开发、测试和分支流程见[开发指南](docs/development.md)。修改行为前先看[产品说明](docs/product.md)和[设计约束](docs/design.md)。

在仓库根目录运行基础检查。集成测试需要 Git，竞态检测需要 C 工具链：

```bash
go vet ./...
go test -race -count=1 ./...
```

提交 Issue 时，请附上复现步骤、预期结果和实际表现。提交 Pull Request 时，请说明改动原因和验证结果。请用合成数据复现问题，不要附上真实数据库、私人正文、请求地址或密钥。

## 许可证

Memento 采用 [MIT 许可证](LICENSE)。第三方组件的许可见各自目录中的许可证文件。
