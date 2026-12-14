# 工程决策与踩坑记录

这里记录会影响后续实现的选择和已遇到的问题。记录事实、取舍与验证结果；未完成的想法标明为待办，不写成项目现状。

## 记录模板

### YYYY-MM-DD：简短标题

- **背景与问题**：在哪个场景出现了什么问题？
- **证据与根因**：相关代码、复现步骤、测试或数据是什么？
- **方案与取舍**：采用什么方案？考虑过哪些替代方案，为什么这样选？
- **验证**：运行了什么测试或测量？结果如何？
- **后续风险**：还有什么未解决？
- **关联**：分支、提交、Issue 或相关文档。

## 既有问题索引

- 一致性哈希的再平衡死锁、并发计数与节点分布问题，详见 [一致性哈希问题及解决](一致性哈希问题及解决.md)。该文档含问题现象、修复方案和回归测试说明。
- 本地缓存的 LRU 与 LRU-2 选型和实现分析，详见 [LRU 与 LRU-2 分析](lru-and-lru2-analysis.md)。

## 决策记录

### 2026-12-14：按变更创建分支并保留决策记录

- **背景与问题**：后续要继续改造缓存项目，需要能按功能回顾、验证和回滚改动。
- **方案与取舍**：每项功能或 Bug 修复从最新 `main` 建独立分支，验证后合并；用本文持续记录重要问题和技术选择。具体操作约束见 [AGENTS.md](../AGENTS.md)。
- **验证**：本次文档改动在 `docs/project-workflow` 分支完成并检查变更范围。
- **后续风险**：现有代码的正确性与多节点语义仍需按后续任务逐项验证。

### 2026-12-14：每个 key 由单一节点处理读写

- **背景与问题**：原 `Group.Set/Delete` 先改接入节点的本地缓存并立即返回，再异步同步哈希环选中的节点。`Get` 又先读本地值，导致两个节点可能返回不同版本；远端失败也不会反馈给写入方。
- **证据与根因**：`group_owner_test.go` 先复现了非负责节点读到旧值、负责节点故障时写入仍成功、回源与写入竞态覆盖新值，以及节点路由视图不一致时转发风险。
- **方案与取舍**：在本地缓存访问前确定负责节点。非负责节点同步转发 `Get/Set/Delete`，不保留本地副本；无法确定节点或远端失败时返回错误。负责节点按 key 串行化本地读写和回源回填。gRPC 转发请求带标记，目标节点若认为自己不是负责节点则拒绝，避免循环转发。代价是非负责节点访问增加 RPC，负责节点故障期间该 key 不可用。
- **验证**：新增路由、故障、节点视图不一致、并发回源和本机节点发现测试；针对新增场景先确认失败，再修改实现至通过。完整 `go test ./...` 仍有 `store` 包既有的 `TestLRU2StoreLRUEviction` 与 `TestLRU2StoreHitRatio` 两处失败。当前环境的 C 编译器缺少 64 位支持，`go test -race` 无法编译。
- **后续风险**：这不是持久化或强一致数据库；节点变更后内存值可能丢失，需依赖可信 `Getter` 回源。`Delete` 只删缓存，若源数据仍存在，下次读取会再次回源。还需用真实多进程环境验证节点上下线和 gRPC 故障路径。为传递取消与截止时间，`Peer.Get/Delete` 和 `Client.Get/Delete` 增加了 `context.Context` 参数，外部实现需要同步适配。`Cache.Add` 目前不向 `Group` 返回底层存储错误，写入确认语义仍有待补齐。
- **关联**：`feat/single-owner-routing`、`group_owner_test.go`、`group.go`、`server.go`、`peers.go`。

### 2026-12-14：明确 LRU-2 晋升规则并修复并发清理

- **背景与问题**：`store` 中两个测试失败；LRU 的 `GetWithExpiration` 在读锁下调整链表，重复 `Close` 会 panic；LRU-2 与一致性哈希的后台循环没有完整退出路径。
- **证据与根因**：`TestLRU2StoreLRUEviction` 期待未读的 L1 项被挤出时自动进入 L2，与代码和抗扫描污染设计冲突；`TestLRU2StoreHitRatio` 使用任意的 25%～35% 区间，未按四桶、每桶十条计算。新增测试先复现重复关闭、读锁内写、清理中的关闭提前返回及后台循环缺少关闭接口。
- **方案与取舍**：保持“L1 读取命中才晋升 L2”，改用确定的淘汰与每桶容量断言。LRU 读命中统一用写锁更新顺序，过期项同步删除；读路径的并行度会降低，但不会在读锁内写链表。关闭后台循环时发出停止信号并等待退出；一致性哈希环由 `ClientPicker` 负责关闭。
- **验证**：`go test ./... -count=1` 本地通过；新增并发读写、节点增删和关闭回归测试。首次 Linux CI 的普通单测通过，race 步骤暴露了 `TestLRU2StoreConcurrent` 的容量假设：测试写入 1000 条，但 8 桶各只能在 L1 留 100 条，读前可能正常淘汰。将此并发测试的每桶容量设为 1000，单独的淘汰测试继续覆盖容量行为；本地重复运行该测试 20 次及全量测试通过。[更新后的 Linux CI](https://github.com/laptrains/lph/actions/runs/49318296718) 的普通单测与 race 检测均通过。
- **后续风险**：当前 Windows MinGW 编译器不支持 race 检测所需的 64 位模式，本机无法直接运行；LRU-2 的容量仍按条数而非字节计算。淘汰回调在缓存内部锁下运行，回调中不应同步调用同一缓存的 `Close`。
- **关联**：`fix/store-basics-and-races`、`store/lru_concurrency_test.go`、`consistenthash/concurrency_test.go`、`.github/workflows/cache-tests.yml`。

### 2026-12-14：代码审查后的关闭与计数交错补修

- **背景与问题**：独立 review 指出外层 `Cache` 在并发 `Add` 与 `Close` 时可能提前关闭底层 `Store`，`Get` 在等待锁后也可能访问空 `Store`；普通 LRU 的 `Close` 不等待清理结束。哈希环 `Get` 在释放读锁后才更新节点计数，可能把已移除节点写回统计表。
- **证据与根因**：新增 `TestCacheCloseWaitsForInFlightAdd`、`TestLRUCloseWaitsForCleanup` 和 `TestGetHoldsRingReadLockUntilAccounting`，均在补修前失败；补修后通过。
- **方案与取舍**：缓存操作在访问 `Store` 期间持有外层锁，并在锁内复核关闭状态；`Close` 先阻止新操作，等待在途操作退出后再关闭旧 `Store`。LRU 关闭等待清理 goroutine 退出。哈希环保持 `mu → countMu` 顺序，选节点与计数更新位于同一读锁区间。淘汰回调在内部锁下同步执行，明确规定不可重入同一缓存的 API（含 `Close`）。
- **验证**：本地 `go test ./... -count=5` 通过；[补修后的 Linux CI](https://github.com/laptrains/lph/actions/runs/49320596884) 的普通单测和 `go test -race ./...` 均通过。复核后将 LRU 关闭测试改为先写入未过期值、再在锁内设为过期，避免设值阶段阻塞；新增带屏障的节点查询与关闭重叠测试。两项测试各重复运行 100 次通过。
- **后续风险**：回调不可重入是当前接口约束；真实 etcd 节点发现和跨进程关闭仍需要单独集成测试。
- **关联**：`a09ee73`、`cache_concurrency_test.go`、`store/lru_concurrency_test.go`、`consistenthash/concurrency_test.go`。
