# FeedCore Repository Guidelines

## 核心参考文档

开始改动前，优先以仓库内文档为事实来源，不要凭猜测推断约定：

- 工程与分层规范（含模块标签与质量红线）：`docs/engineering.md`
- Git 与研发协作规范（PRD、分支、Commit、PR）：`docs/git-guide.md`
- 系统架构与核心链路：`docs/architecture.md`
- 产品范围与模块索引：`docs/product.md`、`docs/modules/README.md`
- OpenSpec 规格基线：`openspec/project.md`
- 行为准则：`CLAUDE.md`

## 协作流程（Skills）

流程型规范以 skill 形式维护在 `.claude/skills/`；`.agents/skills/` 是它的同步拷贝，供其他 agent 工具发现（不使用 symlink 以兼容跨平台检出）。修改任意 skill 后必须同步两处保持一致。执行以下动作前，必须先读取并遵循对应 `SKILL.md`——即使当前工具没有原生 skill 支持：

- 创建 Issue → `.claude/skills/create-issue/SKILL.md`
- 提交 PR → `.claude/skills/create-pr/SKILL.md`
- 提交前自查 → `.claude/skills/self-review/SKILL.md`

新增功能优先先检查或补充 `openspec/` 变更规格，再按工程规范进入实现。

## 常用命令

- Docker Compose 启动全套依赖与服务：`cd apps && docker compose up --build`（后台运行加 `-d`）
- 停止 / 清理数据卷：`cd apps && docker compose down` / `cd apps && docker compose down -v`
- 校验 Docker Compose 配置：`cd apps && docker compose config`
- 本地一键启动（API + Worker + Web）：`./scripts/start.sh`
- 单独启动 HTTP API：`cd apps/api && go run ./cmd/feed`
- 单独启动异步 Worker：`cd apps/api && go run ./cmd/worker`
- 运行后端全部测试：`cd apps/api && go test ./...`
- 运行单个或匹配测试：`cd apps/api && go test ./test -run TestFeed`
- 运行真实 MySQL 并发/集成测试：`cd apps/api && FEEDCORE_TEST_MYSQL_DSN='root:pwd@tcp(127.0.0.1:3306)/feedcore_test?parseTime=true&loc=Local' go test ./internal/infra/persistence/interaction/`
- Go 格式化与静态检查：`cd apps/api && gofmt -w . && go vet ./...`
- 启动前端开发服务：`npm --prefix apps/web run dev`
- 前端生产构建校验：`npm --prefix apps/web run build`
- OpenSpec 规格查看与严格校验：`openspec list` / `openspec validate --all --strict`

## 架构概览

FeedCore 是一个面向短视频场景的 Feed 系统工程，由 Go 后端（`apps/api`，Go 1.26、Gin、GORM）、React + Vite Web 客户端（`apps/web`）、MySQL、Redis、RabbitMQ 及 Prometheus/Grafana 监控（`apps/monitoring/`）组成。

- **双进程后端入口（`apps/api/cmd/`）**：
  - `cmd/feed/main.go`：HTTP API 服务，加载 `./configs/config.yaml`，初始化 `database/sql` 连接池（由 GORM 复用），在 `interfaces/http/router/router.go` 中完成 `migration.AutoMigrate` 和全量依赖装配，暴露 `/api/*`、`/internal/*`、`/uploads/*`、`/health`、`/metrics`。
  - `cmd/worker/main.go`：异步消费进程（强制依赖 MySQL、Redis、RabbitMQ，并暴露 `:9091/metrics`），运行 `ActionWorker`（互动异步落库）、`FanoutWorker`（视频发布扩散与 Feed 缓存预热）和 `VideoEmbeddingWorker`（视频向量任务）。
- **后端四层结构（`apps/api/internal/`）**：
  - `domain/{module}/`：实体、业务不变量、领域错误、`New*` / `Restore*` 构造函数与 `Repository` 接口。
  - `application/{module}/`：用例编排（`Service`）、游标编解码、幂等控制、异步事件与 Worker 逻辑，通过小接口与 `Option` 函数注入可选基础设施依赖。
  - `infra/`：配置（`config`）、数据库连接池（`database`）、Redis 与 `FeedCache`（`cache`）、RabbitMQ（`mq`）、JWT（`jwt`）、Gin 启动封装（`httpgin`）、Prometheus 指标（`metrics`）、各模块 GORM 持久化（`persistence/{module}/`）及统一迁移入口（`persistence/migration/migration.go`）。
  - `interfaces/http/`：各模块 `dto.go` + `handler.go`、鉴权中间件（`middleware/`，含必需 JWT、可选 JWT 与内部 Token）以及统一装配入口 `router/router.go`（装配顺序：`Repository -> Service -> Handler -> Route`）。
- **模块版图**：
  - 已实现：`account`、`relation`、`video`、`interaction`、`feed`、`recommendation`、`exposure`、`embedding`、`message`、`playback`、`upload`（HTTP/本地文件存储）。
  - 规划中：`review`、`admin`、`governance`（参见 `docs/modules/README.md`）。
- **可选依赖降级**：`cmd/feed` 在 `cfg.Redis.Addr` 或 `cfg.RabbitMQ.URL` 未配置（或 RabbitMQ 连接失败）时自动降级为同步/无缓存路径；`cmd/worker` 明确要求 Redis 与 RabbitMQ 均已配置。
- **Web 前端（`apps/web/`）**：当前保持轻量结构（`src/App.jsx`、`src/main.jsx`、`src/styles.css`），统一通过 `apiRequest` 发起请求；仅在复杂度确实增长时再拆分 `src/pages/`、`src/components/`、`src/lib/api.js`。

## 代码库专属规范

- 遵循 `CLAUDE.md` 的编码行为准则、`docs/git-guide.md` 的协作流程与 `docs/engineering.md` 的详细约定（含第 16 节模块标签、PR 体量红线及根因修复原则）。
- **严格分层依赖**：
  - `internal/domain/` 只允许依赖 Go 标准库，禁止引入 GORM、Gin、Redis、MQ 等外部包。
  - `internal/infra/persistence/{module}/` 的 `model.go` 仅放表结构和 `TableName()`，`gorm.go` 负责返回 Domain 实体，严禁把 `*Model` 泄漏到 Application 或 HTTP 层。
  - `internal/interfaces/http/` 保持薄层：只做参数绑定、鉴权读取、调用 `Service`、通过 `errors.Is` 映射状态码与组装 DTO，不写业务规则。
- **包名与命名约定**：
  - 层级前缀 + 模块名：`domain{module}`、`application{module}`、`infra{module}`、`interfaceshttp{module}`，导入时使用同名别名。
  - 核心类型统一命名为 `Service`、`Handler`、`Repository`（构造函数 `New`），GORM 模型命名为 `{Entity}Model`。
- **API 约定**：
  - 遵循 REST 资源路径（`/api/*` 对外，`/internal/*` 对内且敏感接口挂载内部 Token 鉴权）。
  - 列表接口优先使用稳定排序的游标分页，返回 `items`、`next_cursor`、`has_more`。
  - 可重试写接口支持 `Idempotency-Key`（最长 128 字符）；错误响应统一为简洁 JSON `{"error":"..."}`。
- **数据库与并发安全**：
  - 新增持久化模型必须同步注册到 `internal/infra/persistence/migration/migration.go`。
  - 高频计数拆到独立统计表（如 `video_stat`、`user_relation_stat`），并与事实表写入置于同一事务；涉及高并发 MySQL 写入时注意 InnoDB 间隙锁与加锁顺序（参考 `docs/interaction-deadlock-fix-2026-11-15.md`）。
- **配置与路径**：
  - 不硬编码端口、密钥、DSN 或环境地址，统一通过 `infraconfig.LoadConfig` 从 YAML 加载；本地媒体上传目录由 `./uploads` 管理并通过 `/uploads/*` 暴露。
- **文档同步**：
  - 新增或变更接口、模块、核心链路、性能策略或前端页面时，按 `docs/engineering.md` 第 15 节同步更新对应文档与 `openspec/`。

## 测试规范

- API 流程与 Worker 行为测试位于 `apps/api/test/*_test.go`，使用内存仓储/缓存/MQ 替身（如 `memoryFeedRepo`、`memoryFeedCache`），确保 `go test ./...` 无需外部中间件即可快速运行。
- 基础设施单元测试就近放在包内（如 `internal/infra/cache/feed_cache_test.go`、`internal/infra/database/database_test.go`）。
- 依赖真实 MySQL 引擎特性的测试（如 InnoDB 间隙锁回归测试 `internal/infra/persistence/interaction/gorm_mysql_test.go`）通过 `FEEDCORE_TEST_MYSQL_DSN` 环境变量触发，未配置时自动 `t.Skip`。
- 新增或修改接口时至少覆盖：成功路径、参数错误（`400`）、鉴权/权限错误（`401`/`403`）、幂等重复请求、游标分页稳定性及关键状态/计数变化。
- 提交前按改动范围跑齐验证：后端变动跑 `cd apps/api && go vet ./... && go test ./...`，前端变动跑 `npm --prefix apps/web run build`，Compose 变动跑 `cd apps && docker compose config`，规格变动跑 `openspec validate --all --strict`。
