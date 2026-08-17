# BENZHI_README

## 项目说明

- 项目：VanceMichael/go-annotation-51
- 项目用途：A production-grade Go backend that implements a cross-port collaborative Arctic Express booking fulfillment mechanism for Yangtze River Delta new-energy export enterprises shipping to European hub ports (Rotterdam, Hamburg) during peak season.
- Go 工具链：`golang:1.26`
- 前端工具链：无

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

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh benzhi-task-46-amd64 linux/amd64
./build_benzhi_docker.sh benzhi-task-46-arm64 linux/arm64
docker run -it benzhi-task-46-amd64:latest
docker run -it --platform linux/arm64 benzhi-task-46-arm64:latest
```

## 题目验证命令

1. 预期退出码 0：`go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -run "TestOverdueBookingCanTransitionToDelivered|TestDepartedAndOverdueReachDelivered|TestMarkDeliveredAfterOverdueMarksDelivered|TestHTTP_DeliverOverdueBooking" -count=1`
2. 预期退出码 0：`go test -buildvcs=false -count=1 ./...`
3. 预期退出码 0：`go build ./... && go vet ./... && gofmt -l .`

## Bug 复现

Bug 现象、触发步骤和完整错误信息见 `BUG_REPRO.md`。
