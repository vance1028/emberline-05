# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

按时间先后创建两张工单后，工单列表却把后创建的工单排在前面。请修复列表顺序，使结果始终按创建时间从早到晚返回，同时保持类型筛选和返回对象隔离行为不变。

## 含 Bug 版本

- 仓库：vance1028/emberline-05
- 仓库地址：https://github.com/vance1028/emberline-05.git
- parent SHA：ceb8f4c7807433452ce3cf35e49f893c1920ffe5

## 复现步骤

```bash
git clone -- https://github.com/vance1028/emberline-05.git bug-repro
cd bug-repro
git checkout --detach ceb8f4c7807433452ce3cf35e49f893c1920ffe5
go test ./internal/app -run TestListWorkOrdersReturnsChronologicalOrder -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/app -run TestListWorkOrdersReturnsChronologicalOrder -count=1 -v
=== RUN   TestListWorkOrdersReturnsChronologicalOrder
    service_test.go:321: order = [0x3efd9e3f2780 0x3efd9e3f2640], want WO-INSP-0001 before WO-INSP-0002
--- FAIL: TestListWorkOrdersReturnsChronologicalOrder (0.00s)
FAIL
FAIL	github.com/ejina/ess-ops/internal/app	0.002s
FAIL

```

stderr：

```text
warning: internal/app/service_test.go has type 100755, expected 100644
warning: internal/app/service_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/app -run TestListWorkOrdersReturnsChronologicalOrder -count=1 -v
=== RUN   TestListWorkOrdersReturnsChronologicalOrder
    service_test.go:321: order = [0x339d5d9d4780 0x339d5d9d4640], want WO-INSP-0001 before WO-INSP-0002
--- FAIL: TestListWorkOrdersReturnsChronologicalOrder (0.01s)
FAIL
FAIL	github.com/ejina/ess-ops/internal/app	0.085s
FAIL

```

stderr：

```text
warning: internal/app/service_test.go has type 100755, expected 100644
warning: internal/app/service_test.go has type 100755, expected 100644

```

## 通过条件

定向测试证明较早创建的工单先返回、较晚创建的工单随后返回；internal/app、全量测试、构建和 vet 全部通过。
