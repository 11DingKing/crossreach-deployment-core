# BENZHI_README

这是一个 Go 后端服务，用于协调跨区域机器人设备从合作立项、清关到货、安装培训、独立验收到质保退场的完整交付生命周期。

## 环境要求

- Go 1.24.0 或兼容的 1.24.x 工具链
- SQLite 由 Go 驱动内置，无需单独安装数据库服务
- Docker 24 或更高版本（用于容器构建）

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd '/app' && GOTOOLCHAIN=local go build ./...

# 启动
cd '/app' && GOTOOLCHAIN=local go run ./cmd/server

# 测试
cd '/app' && GOTOOLCHAIN=local go test ./...
```

服务默认监听 `:8080`，数据保存在 `./crossreach.db`。可通过 `CROSSREACH_HTTP_ADDR`、`CROSSREACH_DATABASE_PATH` 和会话、worker 相关环境变量调整运行配置。

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh crossreach-benzhi-amd64 linux/amd64
./build_benzhi_docker.sh crossreach-benzhi-arm64 linux/arm64
docker run -it crossreach-benzhi-amd64:latest
docker run -it --platform linux/arm64 crossreach-benzhi-arm64:latest
```
