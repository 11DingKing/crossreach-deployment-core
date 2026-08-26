# CrossReach Deployment Core

CrossReach 是跨境机器人部署交付控制后端。它把合作项目、设备批次、场地、清关到货、安装调试、培训、独立验收、质保维护和退场处置放在同一条可审计生命周期中，并在机构、角色与区域边界内协调设备、备件、工程师档期和培训名额。

系统使用 Go 1.24、SQLite、版本化 migration 和事务性 worker。核心写路径把业务状态、审计事件、幂等回执及后台续办任务作为一致性单元处理；请求取消和截止时间会沿 HTTP、service、repository 与 worker 传播。

## 本地运行

```bash
cp .env.example .env
go mod download
CROSSREACH_DATABASE_PATH=./crossreach.db go run ./cmd/server
```

默认监听 `:8080`。首次启动会创建 migration 和引导协调员账号；生产环境必须通过环境变量更换引导密码。

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
```

## 验证

```bash
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

## Docker

```bash
docker build --platform linux/amd64 -t crossreach:amd64 .
docker run --rm -p 8080:8080 crossreach:amd64
```

生产镜像默认运行 `crossreach-server`，使用 `/data/crossreach.db`，同时提供容器健康检查。`benzhi.Dockerfile` 保留完整 Go 工具链，供隔离环境内离线编译和测试。

## 主要 API

- `POST /v1/auth/login`、`POST /v1/auth/logout`：创建与撤销持久化会话。
- `POST /v1/projects`、`GET /v1/projects`：建立并查询受区域约束的合作项目。
- `POST /v1/deliveries/arrivals`：幂等确认设备到货并推进关联里程碑。
- `POST /v1/resources/reservations`：竞争式预留备件或设备资源。
- `POST /v1/training/enrollments`：按项目、角色和容量登记培训人员。
- `POST /v1/acceptances`：由独立验收角色提交分阶段结论。
- `GET /healthz`、`GET /readyz`：存活与依赖就绪检查。
