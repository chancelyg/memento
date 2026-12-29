# Memento

自托管的个人网站：用 Markdown 发布博客文章，展示收藏，随手记下片语，并在同一站点写只给自己看的日记。单个 Go 可执行文件加一个数据目录（SQLite）运行，前端资源随程序发布。

## 文档

| 文档 | 内容 |
| --- | --- |
| [README.md](README.md) | 安装、写作发布、部署与备份 |
| [docs/product.md](docs/product.md) | 产品行为：首页、文章、留言、收藏、片语、日记、后台 |
| [docs/design.md](docs/design.md) | 产品与设计约束：兼容性、访问身份、数据写入、输入安全、界面约定。改动行为前必读 |
| [docs/writing.md](docs/writing.md) | 写作指南：内容仓库、文章头、正文、加密文章。编译进程序，在后台「写作指南」中展示 |
| [docs/api.md](docs/api.md) | 外部程序接入的 HTTP API |
| [docs/development.md](docs/development.md) | 开发流程：工作区、代码结构、测试、整合与推送 |

## 目录

| 路径 | 内容 |
| --- | --- |
| `cmd/memento` | 程序入口 |
| `internal/app` | 命令行、服务组装，以及跨模块的集成测试 |
| `internal/web` | 路由、页面渲染，内嵌模板与静态资源 |
| `internal/auth`、`internal/config` | 登录会话、API 密钥、运行配置 |
| `internal/content` | 文章解析、发布、阅读许可、Webhook |
| `internal/diary`、`internal/phrase`、`internal/favorite`、`internal/comment`、`internal/setting` | 日记、片语、收藏、留言、站点设置 |
| `internal/database` | SQLite 打开与建库脚本 |
| `deploy` | systemd 与 Nginx 示例 |
| `scripts` | 外部客户端示例 |
| `tests` | 前端资源检查 |

## 常用命令

```bash
CGO_ENABLED=0 go build -trimpath -o memento ./cmd/memento
go vet ./...
go test -race -count=1 ./...
python3 -B tests/check_ui.py
```

预览、按模块选测和完整检查见[开发指南](docs/development.md)。

## 开发规则

- 主工作区保持在 `main`，每个任务在 `.worktrees/<任务名>` 中开发，整合流程见[开发指南](docs/development.md#工作区)。
- 提交、合并、推送、部署和清理分别需要授权。
- 测试使用临时库和合成数据。数据目录、`.env`、密钥和私人内容不得进入 Git、日志或提交说明。
- 行为变化时同步更新对应文档。
