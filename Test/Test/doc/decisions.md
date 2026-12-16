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

### 2026-12-16：移除 LRU2 热路径调试输出

- **背景与问题**：`store/lru2.go` 的 `Get` 在 L1 命中与过期删除路径中调用 `fmt.Println` 输出调试信息，每次读取都会写标准输出，带来不必要的开销并干扰性能测量。
- **证据与根因**：`Get` 中 L1 命中迁移到二级缓存以及两处过期删除分支各有一处 `fmt.Println`；`store/strategy_comparison_test.go` 注释已标注 benchmark 数字受其影响。
- **方案与取舍**：删除这 3 处调试输出及不再使用的 `fmt` 导入，并同步更新测试注释。
- **验证**：`go test ./... -count=1` 全部通过。
- **后续风险**：无功能影响；后续如需调试输出可改用可开关的日志。
- **关联**：`store/lru2.go`、`store/strategy_comparison_test.go`。

### 2026-12-16：修复 ClientPicker 自节点缺失与哈希环配置

- **背景与问题**：接入 etcd 进行多节点联调时，首轮请求全部失败；修复自身入环后，仍有约 3% 请求报 `owner changed while forwarding request`。
- **证据与根因**：
  1. `ClientPicker` 的 `fetchAllServices` 与 `handleWatchEvents` 都跳过 `selfAddr`，构造时也未把自身加入 `consHash`，导致 `PickPeer` 永远返回其他节点；转发到对端后，对端的 `checkForwardedOwner` 同样认为自己不是 owner，返回 `FailedPrecondition`。
  2. 修复自身入环后仍有错误：`consistenthash.Map` 的后台 balancer 每秒基于本节点观测到的请求分布独立调整虚拟节点数（`LoadBalanceThreshold=0.25`），各节点环因此漂移，对同一 key 的 owner 判断不一致。联调中 1s 内 10911 次请求出现 365 次该类错误。
- **方案与取舍**：`NewClientPicker` 通过 `newPickerHash` 将自身地址加入环，并新增 `WithHashConfig` 选项（对传入配置做复制、默认值补全与区间校验）；新增单测 `TestNewPickerHashIncludesSelf`、`TestNormalizeHashConfig`。多节点验证通过 `WithHashConfig` 固定虚拟节点数并关闭动态 rebalance，保证各节点环一致。生产默认配置暂未改动，动态 rebalance 的跨节点一致性留待后续设计决策。
- **验证**：`go test ./... -count=1` 通过。3 节点、500k key × 1KB、本机 16 核同时运行客户端与 3 个服务端：混合 80/20 uniform 16 并发 QPS 14,615、P50 1.02ms、P99 3.08ms、0 错误、写后读 50k 0 mismatch、跨节点一致性 5000/5000；只读 uniform 64 并发 QPS 22,352、P50 2.35ms、P99 10.28ms、0 错误、一致性 5000/5000。
- **后续风险**：动态 rebalance 在分布式多节点下会造成 owner 漂移，需要决定移除本地自适应 rebalance、改为全局同步/版本化环，还是默认固定环。`Server.Start` 中传给 `registry.Register` 的 `stopCh` 是局部变量，与 `Server.Stop` 关闭的 `s.stopCh` 不是同一个 channel，节点停止后 etcd 注册依赖租约约 10s 过期。3 节点验证为同机多进程部署，未覆盖真实跨机网络、节点上下线及故障切换。
- **关联**：`peers.go`、`group_owner_test.go`。

### 2026-12-16：单机读路径优化（LRU 分片锁、过期扫描拆分、Group 快路径与 keyLock 去分配）

- **背景与问题**：LRU 的 `Get` 使用全局写锁，单机并发读无法随并发扩展（16 并发约 85 万 QPS，64 并发 P99 约 928µs）；`lruCache.SetWithExpiration` 每次写入都会全量扫描 `expires` 表；`Group.Get` 命中缓存也要获取 key 锁；`Group.keyLock` 每次调用都会分配哈希对象和字节切片。
- **证据与根因**：`lruCache.mu` 本身已是 `sync.RWMutex`，但 `Get` 命中需要 `MoveToBack`、过期需要删除节点，属于写操作，不能直接降级为 `RLock`；并发瓶颈来自所有 key 共用一把锁。`evict()` 在每次 Set 时遍历整个 `expires` map，设置过期时间的缓存写入复杂度为 O(n)。`keyLock` 中的 `fnv.New32a()` 与 `[]byte(key)` 产生每次操作的分配。
- **方案与取舍**：
  1. `store/lru.go` 改为按 key 分片（16 片，`MaxBytes <= 0` 或 `< 1MB` 时保持单分片），每片独立 `RWMutex`、链表、map、expires；Get 仍持分片写锁以保持精确 LRU 语义。容量由全局 `usedBytes` 原子计数统一计量，超出 `MaxBytes` 时优先从触发写入的分片淘汰旧项（避免立即淘汰刚写入的新元素），必要时轮询其他分片逐个淘汰；避免单个大对象因分片容量过小被误淘汰。
  2. 将过期清理与容量淘汰拆开：`evictExpired` 仅在清理协程按分片扫描 `expires`；容量淘汰由 `evictIfNeeded` 在 Set/SetMaxBytes 后按全局 `usedBytes` 触发，Set 不再扫描全部过期项；过期项由清理协程与 Get 惰性处理。
  3. `Group.Get` 命中走不加 `keyLock` 的快路径，未命中时再加锁并 double-check；`Group.keyLock` 改为内联 FNV-1a 32 位哈希，去掉分配。
  4. 更新 `TestLRUCloseWaitsForCleanup`、`TestLRUGetWithExpirationUsesExclusiveLock` 以访问分片锁，新增 `TestLRUShardedConcurrentOperations`、`TestLRULargeEntryNotEvictedByShardCap`。
- **验证**：`go test ./... -count=1` 全部通过。1M key × 1KB 本机压测：LRU 只读 16 并发 QPS 从 85.4 万提升到 347 万（P99 从 321.6µs 降到 58.0µs），混合 80/20 从 77.1 万提升到 289 万（P99 341.2µs→58.4µs），并发梯度 c=1/4/16/64 为 52 万/250 万/347 万/495 万（优化前为 87.5 万/90.6 万/85.4 万/78.5 万）；采样校验 0 corrupt、写后读 10 万 0 mismatch、命中率 100%。LRU2 只读 16 并发 478 万、混合 80/20 365 万，均 0 corrupt / 0 mismatch。说明：优化前后两次测量间隔中启动了 Docker/etcd，单线程基线从约 88 万降到约 52 万（环境因子约 0.6），跨环境绝对值不可直接比较，并发扩展趋势与 P99 改善明确。
- **后续风险**：LRU 分片后各片共享全局容量预算，淘汰按分片逐个进行；容量接近上限时淘汰结果可能与单一大 LRU 略有差异；`OnEvicted` 回调可能并发执行（已由后续记录修复）；小容量（`MaxBytes < 1MB` 或未设置）保持单分片。分布式动态 rebalance 一致性、`Server.Start` 停止信号问题仍待处理。
- **关联**：`store/lru.go`、`store/lru_concurrency_test.go`、`group.go`。

### 2026-12-16：串行化 OnEvicted 回调，消除分片/分桶并发回调

- **背景与问题**：上一条记录中 LRU 分片与既有的 LRU2 分桶都会在不同锁下调用 `OnEvicted`，导致同一 Store 的回调可能并发执行，使用方必须自行保证回调线程安全。该风险需要修复，允许为此付出一定性能代价。
- **证据与根因**：LRU 各分片持有独立锁并在 `removeElement`/`Clear` 中直接调用 `shard.onEvicted`；LRU2 各桶在 `cache.put` 淘汰与 `delete` 时直接调用 `s.onEvicted`，不同分片/桶之间没有共享同步。
- **方案与取舍**：LRU 在 `newLRUCache` 中创建一份带 `sync.Mutex` 的包装回调，所有分片与 `Clear` 共用该包装；LRU2 在 `lru2Store` 中新增 `evictMu` 与 `evictFn`，所有 `put`/`delete`/清理路径统一通过 `evictFn` 调用。回调锁使用 `defer` 释放，避免回调 panic 时永久持锁。锁顺序保持“分片/桶锁 → 回调锁”，回调仍不得调用同一个 Store 的方法（包括 `Close`）。代价是淘汰密集且回调较慢时写入吞吐下降。
- **验证**：新增 `TestLRUOnEvictedSerialized` 与 `TestLRU2OnEvictedSerialized`，在并发写入触发多分片/多桶淘汰时于回调内检测并发重叠；两测试重复运行 3 次通过，`go test ./... -count=1` 全部通过。该记录修订上一条中“回调可能并发执行”的结论；不同 Store 实例之间的回调仍可并发。
- **后续风险**：回调仍在存储内部锁下同步执行，不可重入同一 Store 的 API；淘汰密集且回调耗时的场景写入延迟会上升。分布式动态 rebalance 一致性、`Server.Start` 停止信号问题仍待处理。
- **关联**：`store/lru.go`、`store/lru2.go`、`store/store.go`、`cache.go`、`store/lru_concurrency_test.go`、`store/lru2_test.go`。
