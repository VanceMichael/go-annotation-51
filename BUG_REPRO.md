# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

北极快航的超期订舱结不了案了。

后台巡检把一条已开船、但单程已经超过 20 天承诺期的订舱标成了 overdue，赔付也算好了。等船真正到港，我们调交付接口把这票关闭时，接口回了 200、delivered_at 也写进去了，可 status 还是 overdue：

```
$ curl -s -X POST http://127.0.0.1:52296/api/bookings/BKG-000001/deliver
{"id":"BKG-000001", ... ,"status":"overdue","delivered_at":"2026-08-17T09:12:44Z"}
```

没超期的订舱（departed 直接交付）是正常的，status 会变成 delivered。现在超期这一批全卡在 overdue，月度对账里被当成未完成运单，客服每天都在追。跑测试也是红的：

```
$ go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -count=1
--- FAIL: TestOverdueBookingCanTransitionToDelivered (0.00s)
    lifecycle_test.go:15: expected an overdue booking to allow the delivered transition
--- FAIL: TestMarkDeliveredAfterOverdueMarksDelivered (0.00s)
    workflow_test.go:68: expected status delivered after delivering an overdue booking, got overdue
--- FAIL: TestHTTP_DeliverOverdueBooking (0.00s)
    api_behavior_test.go:64: expected status delivered, got overdue
FAIL
```

期望行为：订舱被标记 overdue 之后依然可以正常交付结案，交付完成后状态是 delivered、交付时间照旧记录；未超期订舱的交付路径、以及赔付金额的计算口径都保持不变。

请修掉这个问题，并让 go test ./... -count=1 和 go test -race ./... -count=1 全绿。

## 含 Bug 版本

- 仓库：VanceMichael/go-annotation-51
- 仓库地址：https://github.com/VanceMichael/go-annotation-51.git
- parent SHA：32ada8408230da7f3f760d31fc6cc71c1b81c0d0

## 复现步骤

```bash
git clone -- https://github.com/VanceMichael/go-annotation-51.git bug-repro
cd bug-repro
git checkout --detach 32ada8408230da7f3f760d31fc6cc71c1b81c0d0
go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -run "TestOverdueBookingCanTransitionToDelivered|TestDepartedAndOverdueReachDelivered|TestMarkDeliveredAfterOverdueMarksDelivered|TestHTTP_DeliverOverdueBooking" -count=1
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -run "TestOverdueBookingCanTransitionToDelivered|TestDepartedAndOverdueReachDelivered|TestMarkDeliveredAfterOverdueMarksDelivered|TestHTTP_DeliverOverdueBooking" -count=1
--- FAIL: TestOverdueBookingCanTransitionToDelivered (0.01s)
    lifecycle_test.go:15: expected an overdue booking to allow the delivered transition
--- FAIL: TestDepartedAndOverdueReachDelivered (0.00s)
    lifecycle_test.go:40: overdue -> delivered must be allowed: no transitions defined from status overdue
FAIL
FAIL	arcticexpress/internal/domain	0.218s
--- FAIL: TestMarkDeliveredAfterOverdueMarksDelivered (0.01s)
    workflow_test.go:68: expected status delivered after delivering an overdue booking, got overdue
FAIL
FAIL	arcticexpress/internal/booking	0.127s
--- FAIL: TestHTTP_DeliverOverdueBooking (0.02s)
    api_behavior_test.go:64: expected status delivered, got overdue
FAIL
FAIL	arcticexpress/internal/transport	0.173s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -run "TestOverdueBookingCanTransitionToDelivered|TestDepartedAndOverdueReachDelivered|TestMarkDeliveredAfterOverdueMarksDelivered|TestHTTP_DeliverOverdueBooking" -count=1
--- FAIL: TestOverdueBookingCanTransitionToDelivered (0.00s)
    lifecycle_test.go:15: expected an overdue booking to allow the delivered transition
--- FAIL: TestDepartedAndOverdueReachDelivered (0.00s)
    lifecycle_test.go:40: overdue -> delivered must be allowed: no transitions defined from status overdue
FAIL
FAIL	arcticexpress/internal/domain	0.004s
--- FAIL: TestMarkDeliveredAfterOverdueMarksDelivered (0.00s)
    workflow_test.go:68: expected status delivered after delivering an overdue booking, got overdue
FAIL
FAIL	arcticexpress/internal/booking	0.005s
--- FAIL: TestHTTP_DeliverOverdueBooking (0.00s)
    api_behavior_test.go:64: expected status delivered, got overdue
FAIL
FAIL	arcticexpress/internal/transport	0.005s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

定向测试从红变绿：go test ./internal/domain/ ./internal/booking/ ./internal/transport/ -run 'TestOverdueBookingCanTransitionToDelivered|TestDepartedAndOverdueReachDelivered|TestMarkDeliveredAfterOverdueMarksDelivered|TestHTTP_DeliverOverdueBooking' -count=1 退出码 0
全量回归 go test ./... -count=1 与竞态全量 go test -race ./... -count=1 退出码 0
go build ./... 与 go vet ./... 退出码 0，gofmt -l . 无输出
HTTP 冒烟通过：GET /api/health 返回 {"status":"ok"}；POST /api/bookings 返回 201 且订舱状态 loaded；POST /api/voyages/{id}/suspend 返回 200；POST /api/bookings/{id}/cancel 返回 200
只修改生产代码，不得改动或删除既有测试文件
