# FeedCore

FeedCore 是一个面向短视频场景的高性能 Feed 流系统工程，基于 **Go (Gin + GORM)**、**React + Vite**、**MySQL**、**Redis** 和 **RabbitMQ** 构建，覆盖内容发布、Feed 分发、推荐排序、互动计数、社交关系、曝光反馈、消息通知、播放优化与可观测性监控完整链路。

## 技术栈

- **后端**：Go、Gin、GORM、JWT、Prometheus client
- **前端**：React、Vite、Nginx
- **数据与中间件**：MySQL 8.4、Redis 7.4、RabbitMQ 3.13
- **监控与部署**：Prometheus、Grafana、Docker Compose、Kubernetes (`apps/deploy.yaml`)

## 核心功能

- **账号与鉴权**：用户注册、登录/登出、个人资料查询与更新、JWT 鉴权中间件。
- **视频与上传**：视频/封面上传、静态资源 Range 播放、作品发布、查询与删除。
- **多场景 Feed 流**：时间线流（Timeline）、关注流（Follow，推拉结合）、推荐流（Recommend）、热榜流（Hot），支持稳定游标分页、ID-Detail 分离查询、singleflight 防击穿、TTL 抖动与缓存降级。
- **互动与关系**：点赞、收藏、评论（支持 Redis 分片计数与 RabbitMQ 异步落库）、关注/取消关注、粉丝与关注列表。
- **曝光与推荐**：观看曝光事件上报与去重、推荐候选召回与排序、视频向量（Embedding）异步任务。
- **消息中心**：点赞/评论/关注等事件自动生成站内通知、消息列表、未读统计与已读标记。
- **播放优化**：播放配置下发、预加载视频列表、播放 QoS 质量指标上报。
- **可观测性**：内置 Prometheus 指标采集与 Grafana 监控面板。

## 系统架构

后端采用四层结构（位于 `apps/api/internal/`）：

- `domain/{module}`：领域实体、业务规则、领域错误与仓储接口
- `application/{module}`：用例编排、游标处理、缓存/消息协同与异步 Worker
- `infra`：MySQL/GORM 持久化、Redis 缓存、RabbitMQ 客户端、JWT、配置与 Prometheus 指标
- `interfaces/http`：HTTP Handler、DTO、中间件与路由装配

依赖装配顺序：

```text
Config -> MySQL / Redis / RabbitMQ / JWT -> Repository -> Service -> Handler -> Router
```

后台 `worker` 进程（`apps/api/cmd/worker`）消费 RabbitMQ 事件并执行三类异步任务：
- 互动变更异步持久化（`feedcore.interaction.action_changed`）
- 视频发布后的 Feed 预热与关注流扩散（`feedcore.video.published`）
- 视频向量特征异步计算（`feedcore.video.embedding`）

## 目录结构

```text
.
├── apps/
│   ├── api/                    # Go 后端服务（API + Worker）
│   │   ├── cmd/feed/           # HTTP API 入口
│   │   ├── cmd/worker/         # RabbitMQ 异步消费 Worker 入口
│   │   ├── configs/            # 本地与 Docker 配置文件
│   │   ├── internal/           # domain / application / infra / interfaces
│   │   ├── test/               # API 与 Worker 流程测试
│   │   └── Dockerfile
│   ├── web/                    # React + Vite Web 客户端
│   ├── monitoring/             # Prometheus 与 Grafana 配置及仪表盘
│   ├── docker-compose.yml      # 本地全套容器编排
│   └── deploy.yaml             # Kubernetes 部署清单
├── scripts/
│   └── start.sh                # 本地开发一键启动脚本（API + Worker + Web）
└── template/                   # 静态页面参考模板
```

## 快速启动

### 方式一：Docker Compose（推荐）

前置依赖：Docker、Docker Compose。

```bash
cd apps
docker compose up -d --build
```

常用运维命令：

```bash
# 查看日志
cd apps && docker compose logs -f api worker web

# 停止服务
cd apps && docker compose down

# 停止并清理数据库、Redis、RabbitMQ 及上传数据卷
cd apps && docker compose down -v
```

服务端口与地址：

| 服务 | 地址 |
| --- | --- |
| Web 前端 | `http://127.0.0.1:5173` |
| API 健康检查 | `http://127.0.0.1:8080/health` |
| API 指标 | `http://127.0.0.1:8080/metrics` |
| MySQL | `127.0.0.1:3307`（默认库名 `FeedCore`） |
| Redis | `127.0.0.1:6379` |
| RabbitMQ 管理台 | `http://127.0.0.1:15672` |
| Prometheus | `http://127.0.0.1:9090` |
| Grafana 面板 | `http://127.0.0.1:3000/d/feedcore-overview/feedcore-overview` |

### 方式二：本地开发

确保本机已启动 MySQL、Redis、RabbitMQ，并按需修改 `apps/api/configs/config.yaml`，随后执行：

```bash
./scripts/start.sh
```

脚本会同时启动 API（`:8080`）、Worker（指标端口 `:9091`）和 Web 开发服务器（`http://127.0.0.1:5173`）。

## 核心 API 概览

| 模块 | 主要接口 |
| --- | --- |
| 会话与账号 | `POST /api/sessions`、`DELETE /api/sessions/current`、`POST /api/users`、`GET/PATCH /api/users/me`、`GET /api/users/:userId` |
| 视频与上传 | `POST /api/uploads`、`POST /api/videos`、`GET/DELETE /api/videos/:videoId`、`GET /api/users/:userId/videos` |
| Feed 与曝光 | `GET /api/feed-items`、`POST /api/feed-queries`、`POST /api/video-view-events` |
| 互动 | `PUT/DELETE /api/videos/:videoId/like`、`PUT/DELETE /api/videos/:videoId/favorite`、`GET/POST /api/videos/:videoId/comments`、`DELETE /api/comments/:commentId` |
| 社交关系 | `PUT/DELETE /api/users/me/following/:targetUserId`、`GET /api/users/me/following`、`GET /api/users/me/followers` |
| 消息中心 | `GET/PATCH /api/messages`、`GET /api/message-stats/unread` |
| 播放优化 | `GET /api/playback-config`、`GET /api/preload-videos`、`POST /api/playback-qos-reports` |
| 系统探活与指标 | `GET /health`、`GET /metrics` |

## 测试与构建验证

```bash
# 后端单元测试与编译检查
cd apps/api
go test ./...
go build ./...

# 可选：运行真实 MySQL 并发集成测试
FEEDCORE_TEST_MYSQL_DSN='root:sealos123@tcp(127.0.0.1:3307)/feedcore_test?parseTime=true&loc=Local' \
  go test ./internal/infra/persistence/interaction/

# 前端生产构建
npm --prefix apps/web run build

# 校验 Docker Compose 配置
cd apps && docker compose config
```

## 监控与部署

### Prometheus & Grafana

通过 Docker Compose 启动后，访问 Grafana（默认账号密码 `admin / admin`）：

```text
http://127.0.0.1:3000/d/feedcore-overview/feedcore-overview
```

- 内置面板 `FeedCore / FeedCore Overview` 展示 API QPS、5xx 错误率、API / Feed P95 延迟、Feed 缓存命中率、上传与视频处理耗时及 Worker 任务成功率。
- Prometheus 抓取目标：
  - `feedcore-api`：`api:8080/metrics`
  - `feedcore-worker`：`worker:9091/metrics`
- 指标命名空间：`feedcore_*`

### Kubernetes

仓库提供了完整的 Kubernetes 部署清单 `apps/deploy.yaml`（命名空间 `feedcore`，包含 MySQL、Redis、RabbitMQ、API、Worker 与 Web）。部署前请先构建并推送镜像 `feedcore-api:latest`、`feedcore-web:latest`，并替换 Secret 中的敏感配置：

```bash
kubectl apply -f apps/deploy.yaml
```
