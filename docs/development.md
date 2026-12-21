# 开发指南

本文说明如何在本仓库开发和交付：工作区、代码结构、本地运行、测试和整合流程。改动行为前先看[产品说明](product.md)和[设计约束](design.md)。规则冲突时 [AGENTS.md](../AGENTS.md) 优先。

Go 版本见 [go.mod](../go.mod)。集成测试用 Git 建立一次性本地仓库，竞态检测需要 C 工具链。Python 和 Node 只用于检查，不参与网站构建。

## 工作区

提交、合并、推送、部署和清理分别需要用户授权。讨论或认可方案不等于授权实施。

主工作区固定在 `main`，不直接开发，也不用来临时整合。整合流程参考 [Agentic Coding Worktree](https://www.chancel.me/tech/reference/agentic-coding-worktree)。

1. 开始前确认当前分支及 staged、unstaged、untracked 状态，保留无关修改。
2. 从本地 `main` 已提交的 HEAD 创建分支和工作树，之后的命令都在任务工作树根目录运行：

   ```bash
   git worktree add -b work/<任务名> .worktrees/<任务名> main
   ```

3. 创建前检查同名分支、工作树和路径，冲突时换名，不接管或重置其他任务。记录任务、绝对路径、分支和开发基线 SHA。
4. 依赖尚未合并的分支时，记录上游分支和依赖基线，按[依赖分支](#依赖分支)交付。
5. 不复制或共享 `.env`、本地配置、数据目录和未提交内容。测试使用临时库和合成数据。

## 计划

三个以上独立步骤或跨模块的任务，先列出 TODO、改动范围、影响文件和验证办法，让用户确认。

- 需求讨论到每个细节都明确，再形成计划。
- 计划完成后对照原始讨论复核：范围小、可验证，复用已有组件，不为假想需求抽象。
- 展示计划时只写关键内容，不重复、不堆术语。

## 代码结构

公开网页、后台和外部 API 在同一个 Go 进程中运行，共享业务代码，但不共享访问权限。

- [命令入口](../cmd/memento/main.go)把参数交给 [app/cli.go](../internal/app/cli.go)。启动服务时 [app.go](../internal/app/app.go) 打开数据库、校验配置、解析内嵌模板，再从 SQLite 恢复上次成功发布的文章，不访问内容仓库。
- `app` 组装服务，`web` 把请求交给业务包。业务包（`favorite`、`diary`、`comment`、`content`、`setting` 等）持有所需依赖，不反向引用这两个包。
- 同一功能的网页和 API 走同一个处理器。例如 `/private/favorites` 和 `/api/favorites` 都由[路由](../internal/web/router.go)交给 [favorite.Handle](../internal/favorite/favorite.go)，先由 [auth](../internal/auth/session.go) 分别校验会话或密钥，再用同一套校验写入同一张表。
- [页面代码](../internal/web/pages.go)直接调用业务包的查询方法再渲染模板，不向自己发 HTTP 请求。

所以给收藏加字段时，读写和校验改在 `favorite`，呈现改在 `web`；只调整排列不必改 API。

## 预览页面

只看布局时，可以启动自带示例内容的临时站点：

```bash
MEMENTO_TEST_PREVIEW=yes go test ./internal/app -run '^TestPreview$' -count=1 -timeout=0
```

打开 http://127.0.0.1:28467/ ，用 Ctrl+C 停止。后台可用 admin / test 登录，没有两步验证。临时站点不读取个人数据目录。

要调试首次启动、登录、刷新或重启后的状态，用独立的数据目录运行，首次启动会建站并打印初始密码：

```bash
MEMENTO_DATA=/tmp/memento-dev go run ./cmd/memento
```

**改了模板却看不到变化？** 模板、样式和脚本都在编译时嵌入，需要停止并重新运行程序。文章相反：重启只会恢复上次发布的版本，改完 Markdown 要在后台刷新。

## 修改界面

[模板](../internal/web/templates)使用 Basecoat 1.4.6 官方 Nova。[静态目录](../internal/web/static)包含本地组件、Flatpickr 及中文包和原生 JS。不要改 vendor、覆盖主题变量或引入前端构建链。

| 需要的交互 | 现有做法 |
| --- | --- |
| 保存、次要操作、轻量入口 | 主要按钮、outline、ghost |
| 已选筛选项、删除 | secondary、destructive；删除前确认 |
| 搜索、日期选择 | input-group、Date Picker、Popover、Select |
| 目录、宽表和代码滚动 | scrollbar 或 scrollbar-thin |

排版与断点见[界面约定](design.md#界面约定)。项目样式集中在 [layout.css](../internal/web/static/layout.css)，只处理共享布局、排版和复用组合。不写页面专用覆盖、内联样式、JS 注入样式或 Tailwind 工具类。新增共享组合时，同步调整 [UI 检查](../tests/check_ui.py)。

预览时除了桌面，也看平板和 320–390px 手机，分别检查浅色和深色。长标题、长目录、宽代码和缺图比短示例更能暴露问题。用键盘和触控实际完成操作，查看成功、失败后的页面。

改动资源后，用无缓存浏览器限制外网，检查请求和控制台。再断网重启，确认已有文章可读、后台能登录。更换本地依赖时核对来源、版本、摘要和许可。

## 选测试

业务规则的测试和实现放在同一个包。涉及路由、数据库事务或多个模块的行为，在 [internal/app](../internal/app) 用临时数据库验证。例如，修改日记日期时：

```bash
go test ./internal/diary -run TestNextDate
go test ./internal/app -run Diary
```

前一条验证闰日、跨年和日期上限。后一条通过 HTTP 验证实际写入、版本冲突和删除后的行为。

改登录时还要覆盖重放、撤销和事务回滚；改文章发布时，检查刷新失败后原内容仍可读，未授权者拿不到保护文章的附件。前端改动另跑：

```bash
python3 -B tests/check_ui.py
for f in internal/web/static/*.js; do node --check "$f"; done
```

## 完整检查

[CI 工作流](../.github/workflows/ci.yml)定义格式、依赖校验、竞态、漏洞扫描和构建步骤。要在本地查看哪些分支还没有测试覆盖：

```bash
out=$(mktemp -d)
go vet ./...
go test -race -count=1 -coverpkg=./... -coverprofile="$out/cover.out" ./...
go tool cover -func="$out/cover.out"
go tool cover -html="$out/cover.out" -o "$out/coverage.html"
```

集成测试会经过多个包，合并报告末尾的 total 才是总体语句覆盖率。扫描已知 Go 漏洞时，用同一终端里的输出目录。下载工具和漏洞数据库需要联网。

```bash
CGO_ENABLED=0 go build -trimpath -o "$out/memento" ./cmd/memento
GOBIN="$out" go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
"$out/govulncheck" ./...
"$out/govulncheck" -mode=binary "$out/memento"
```

推送 `v*` 标签会触发[发布工作流](../.github/workflows/release.yml)：先调用 CI 工作流跑同一套检查，通过后由 [GoReleaser](../.goreleaser.yaml) 构建各平台压缩包和校验和并发布，版本号即标签名，`memento version` 可查看。正式版用 `vX.Y.Z`，带 `-` 的标签（如 `v2.1.0-rc.1`）作为预发布。更新日志取上一个标签以来的提交。两个工作流都不部署，服务器按 [README](../README.md#升级) 手动升级。本地检查配置可运行 `goreleaser check` 和 `goreleaser release --snapshot --clean`。推送需单独授权，见[推送](#推送)。

## 提交前自检

按改动范围[选测试](#选测试)，提交前至少通过：

```bash
test -z "$(gofmt -l cmd internal)"
go vet ./...
go test -race -count=1 ./...
```

界面改动另跑 UI 检查和 JS 语法检查。最后检查 diff 和 Git 状态，重点看接口兼容、[设计约束](design.md)、错误处理和多余抽象。代码、测试和文档一并提交到任务分支。

## 整合

获准合并后按以下步骤完成，无需逐步确认。任一步遇到未解决冲突、验证失败、`main` 变化或 Git 状态不明时，停止并保留现场报告。禁止 reset、强制移动 `main`、覆盖主工作区，或复制功能工作树伪造整合结果。

### 仓库级互斥

更新 `main`、整合和清理必须串行，其他工作树可以继续开发。在共享 Git 目录原子创建锁文件，记录任务、会话和开始时间：

```bash
lock="$(git rev-parse --git-common-dir)/agent-integrate.lock"
( set -o noclobber; printf 'task=%s\nstarted=%s\n' "<任务名>" "$(date -Is)" > "$lock" )
```

所有会话共用这一把锁，`git worktree lock` 不能代替它。取得锁才更新 `main`，持有到整合、检查和获准的清理结束。锁被占用时报告持有信息，不抢占，不因超时删除；疑似遗留须确认持有者已结束，无法确认就询问。只释放本会话的锁。锁约束不了其他克隆和人工操作，仍要核对实际 SHA。

### 冻结与整合

1. **冻结源内容。** 确认任务的代码、测试和文档都已提交；有遗漏只在授权范围内补提交本任务内容。停止写入，记录 `source_sha`。
2. **更新基线。** 主工作区须在 `main` 且没有任何改动。有 upstream 时先 fetch，只做快进。快进前检查待写路径是否与 ignored 文件（如数据目录）重名，只看名称和用途，不读内容；有碰撞就停止。
3. **隔离整合。** 记录更新后的 `base_sha`，从它创建 `integrate/<任务名>` 和 `.worktrees/integrate-<任务名>`，在其中 squash 冻结的 `source_sha`。不使用可变的分支名，不复制未提交文件。
4. **处理冲突。** 弄清双方意图，只在整合工作树里解决，不整体选 ours/theirs，不用旧文件覆盖主线。拿不准就询问，解决后重新审查和验证。
5. **审查与验证。** 相对 `base_sha` 审查差异，只包含本任务和必要文档。对照开发基线到 `base_sha` 之间进入主线的变化，核对共享接口、调用链和业务约束，保留后来的功能。在整合工作树完整验证并回归受影响的功能；没有文本冲突不代表没有语义冲突。
6. **生成交付提交。** 按仓库风格创建一个提交，记录 `integrated_sha`，确认它的父提交是 `base_sha`。复核源分支仍是 `source_sha`，源工作树没有新改动，整合工作树干净；源内容有变化就重新冻结和验证。
7. **推进主线。** 持锁回到主工作区，复核在 `main`、状态干净、HEAD 为 `base_sha`、整合分支为 `integrated_sha`，再次检查路径碰撞后执行：

   ```bash
   git merge --ff-only --no-overwrite-ignore integrate/<任务名>
   ```

8. **合并后检查。** 确认 HEAD 为 `integrated_sha`，检查状态并运行必要验证。不能快进时不强制，基于新的 `main` 重新整合。SHA 和历史关系不能代替内容与行为检查。

### 依赖分支

`main → A → B` 按依赖顺序交付。A 被 squash 后，不能凭祖先关系或提交数认定 B 的提交都是新增。记录 A 的 `source_sha` 和交付提交，对照 B 的依赖基线区分已交付和 B 独有的变化，在独立整合工作树验证组合结果。只在没有歧义时选择性重放 B 的提交，不改写仍在使用的 A、B 分支；混合提交、交叉修改或依赖不明时报告并另行制定方案。

### 推送

只有明确获准才推送。推送前确认代码、测试和文档已全部提交，`main` 状态正确；推送后检查远端结果。推送 `v*` 标签会触发发布。

## 汇报

任务结束时回顾计划、开发和整合是否按预期完成，记录遇到的问题和改进建议，然后向用户汇报：

- 主要改动文件、执行和未执行的检查；
- 分支、工作树和 Git 状态，提交、合并、推送分别是否完成；
- 涉及整合时，另列 `source_sha`、`base_sha`、`integrated_sha` 以及保留或清理的对象。
