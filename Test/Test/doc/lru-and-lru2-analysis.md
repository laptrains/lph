# KamaCache-Go 本地缓存淘汰策略：LRU 与 LRU-2 分析

> 分析对象：`store/lru.go`、`store/lru2.go`、`store/store.go`、`cache.go`、`group.go`  
> 结论先行：**LRU 解决"容量有限时留谁"，LRU-2 解决"只来一次的数据不要把常客挤走"**。

---

## 一、背景

### 1.1 项目背景：本地缓存是回源压力的第一道闸门

KamaCache-Go 是一个分布式缓存项目，请求链路如下：

1. `Group.Get` 先查本地缓存 `mainCache`（`group.go:144-149`）；
2. 本地未命中，再通过一致性哈希选节点、走 RPC 或从 `Getter` 回源（`group.go:151-154`、`group.go:308-332`）；
3. 拿到数据后调用 `Add` / `AddWithExpiration` 回填本地缓存（`group.go:299-302`）。

也就是说：**本地缓存命中率直接决定回源次数和尾延迟**。而进程内内存有限，不可能装下全量数据，所以必须有一套淘汰策略决定"谁留下、谁离开"。这就是 `store` 包存在的意义。

`store` 包通过统一的 `Store` 接口（`store/store.go:11-19`）提供两种实现，由 `CacheType` 工厂选择（`store/store.go:24-59`）：

| 实现 | 源码 | 默认是否启用 | 定位 |
| --- | --- | --- | --- |
| `lruCache` | `store/lru.go` | 否（`NewStore` 的 default 分支） | 经典 LRU，简单直观、按字节控内存 |
| `lru2Store` | `store/lru2.go` | **是**（`cache.go:38`） | 两级 LRU + 分桶，抗缓存污染、高并发优化 |

### 1.2 问题背景：LRU 的"一次性数据污染"

LRU 的假设是：**最近访问过的数据，未来大概率还会被访问**。这个假设在大多数场景成立，但遇到下面这类流量就会失效：

- 全表扫描、批量导入、离线报表；
- 爬虫抓取冷数据；
- 大促结束后大量只访问一次的 key；
- 冷启动时的批量预热。

以一个具体序列为例（缓存容量 2 条）：

| 步骤 | 操作 | LRU 缓存内容（左冷右热） | 结果 |
| --- | --- | --- | --- |
| 1 | `Set H` | `[H]` | 热点 H 入缓存 |
| 2 | `Get H` | `[H]` | 命中，H 刷新到热端 |
| 3 | `Set S1` | `[H, S1]` | 扫描数据 S1 入缓存 |
| 4 | `Set S2` | `[S1, S2]` | **H 被挤出** |
| 5 | `Get H` | 未命中 | 回源，延迟抖动 |

旅游团（S1、S2）洗完脚就再也不来，却把常客（H）赶走了。这是 LRU 的结构性缺陷：**一次访问就获得"正式居民"待遇**。

### 1.3 LRU-2 的核心思想：两次访问才认定为热点

LRU-2（属于 LRU-K 思路，K=2）给数据加了一道"观察期"：

- 新数据先进 **L1（观察区 / probation）**，位置少、淘汰快；
- 只有在 L1 中被再次命中一次，才被"验证"为热点，晋升到 **L2（保护区 / protected）**；
- L2 中的数据只在 L2 内部调整顺序，不再回到 L1；
- 扫描数据最多在 L1 里互相挤，**碰不到 L2 里的常客**。

同样上面的序列（L1、L2 各 2 条）：

| 步骤 | 操作 | L1 | L2 | 结果 |
| --- | --- | --- | --- | --- |
| 1 | `Set H` | `[H]` | 空 | 新客坐观察区 |
| 2 | `Get H` | `[H(墓碑)]` | `[H]` | 二次访问，晋升保护区 |
| 3~6 | `Set S1..S4` | 只在 L1 内滚动淘汰 | `[H]` 不动 | 扫描数据无法污染 H |
| 7 | `Get H` | 未命中 | **命中** | 免于回源 |

> 注：这份实现的晋升发生在 L1 命中时（`store/lru2.go:61-74`），即"写入 + 一次读取"共两次接触即可晋升。从队列结构看更接近 **2Q（Two Queues）**，而不是严格意义上需要维护 K 次访问历史计数的 LRU-K。

### 1.4 工程背景：锁竞争与 GC 压力

除了命中率，原项目在 `lruCache` 中还暴露了两个高并发问题：

1. **全局锁竞争**：单个 `sync.RWMutex` 保护整个缓存；并且 `Get` 因需改写链表顺序，采用"读锁取值 → 释放 → 写锁搬节点"的两段式（`store/lru.go:55-87`），并发越高锁竞争越明显。
2. **GC 压力**：`container/list` 每个节点是一次堆分配，value 是 `interface{}` 装箱，链表节点之间靠指针跳转，缓存局部性差。

`lru2Store` 对此做了针对性优化：**分桶降低锁粒度**、**预分配数组 + 下标模拟链表消除逐节点分配**、**原子粗时钟减少 `time.Now()` 系统调用**。

---

## 二、技术方案

### 2.1 整体架构

```
Group.Get
   ↓ 未命中
Getter / Peer RPC 回源
   ↓ 回填
Cache.Add → store.Store.Set
   ↑
Cache.Get → store.Store.Get

store.NewStore(CacheType, Options)
   ├── LRU  → newLRUCache(opts)   // MaxBytes
   └── LRU2 → newLRU2Cache(opts)  // BucketCount / CapPerBucket / Level2Cap
```

配置集中在 `store.Options`（`store/store.go:29-37`），由 `CacheOptions` 透传（`cache.go:68-78`）：

| 参数 | LRU 是否使用 | LRU-2 是否使用 | 含义 |
| --- | --- | --- | --- |
| `MaxBytes` | ✅ | ❌ | 全局字节预算，超过即淘汰 |
| `BucketCount` | ❌ | ✅ | 分桶数量，向上取 2 次幂 |
| `CapPerBucket` | ❌ | ✅ | 每桶 L1（观察区）条数容量 |
| `Level2Cap` | ❌ | ✅ | 每桶 L2（保护区）条数容量 |
| `CleanupInterval` | ✅ | ✅ | 过期项后台清理周期 |
| `OnEvicted` | ✅ | ✅ | 淘汰回调 |

**注意：两套容量参数互不通用。** LRU-2 不按字节淘汰，一个 1MB 的 value 和一个 10B 的 value 都只算 1 条；切实现时 `MaxBytes` 会完全失效。

### 2.2 LRU 方案（`store/lru.go`）

#### 数据结构

| 字段 | 作用 |
| --- | --- |
| `list *list.List` | 双向链表，`Front` 最冷、`Back` 最热 |
| `items map[string]*list.Element` | key → 链表节点，O(1) 定位 |
| `expires map[string]time.Time` | key → 绝对过期时间 |
| `usedBytes / maxBytes` | 当前 / 允许的最大字节数（`len(key)+value.Len()`） |
| `mu sync.RWMutex` | 全局读写锁 |
| `cleanupTicker / closeCh` | 后台定时清理与优雅关闭 |
| `onEvicted` | 淘汰回调 |

#### 关键行为

- **`Get`**：读锁查节点并校验过期 → 释放读锁 → 写锁 `MoveToBack(elem)`。过期项通过 `go c.Delete(key)` 异步清理，避免在读锁内做删除（`store/lru.go:64-70`）。
- **`Set` / `SetWithExpiration`**：key 已存在则更新值并刷新到热端，同时增量调整 `usedBytes`；不存在则 `PushBack` 并累加字节，随后触发 `evict`（`store/lru.go:94-132`）。value 为 nil 等价于删除。
- **`evict`**：先遍历 `expires` 清理所有过期项，再 `for usedBytes > maxBytes` 从 `list.Front()` 逐个淘汰（`store/lru.go:185-204`）。
- **后台清理**：`cleanupLoop` 按 `CleanupInterval` 定时调用 `evict`，`Close` 停止 ticker 并关闭 `closeCh`（`store/lru.go:206-226`）。
- **附加能力**：`GetWithExpiration`、`GetExpiration`、`UpdateExpiration`、`SetMaxBytes`（改预算后立即触发淘汰）。

#### 优缺点

优点：实现简单、语义直观、按字节控制内存精确，`Value.Len()` 让大 value 得到正确对待。

局限：抗扫描污染能力为零；全局锁限制吞吐；逐节点堆分配带来 GC 压力；`GetWithExpiration` 在 `RLock` 下调用 `MoveToBack`（`store/lru.go:248、253`），属于读锁内写共享数据，存在数据竞争隐患。

### 2.3 LRU-2 方案（`store/lru2.go`）

#### 分层结构

```
lru2Store
├── locks[mask+1]              每桶一把 sync.Mutex
└── caches[mask+1][2]          每桶两级 cache
      ├── [0] L1：CapPerBucket   观察区（新数据、扫描数据）
      └── [1] L2：Level2Cap      保护区（被验证过的热点）
```

分桶通过 `hashBKRD(key) & mask` 定位（`store/lru2.go:53-56`），`mask` 由 `maskOfNextPowOf2(BucketCount)` 得到（`store/lru2.go:213-225`），因此桶数总是 2 的幂，可用位与替代取模。

#### 单个 `cache` 的预分配数组链表

```go
type cache struct {
    dlnk [][2]uint16       // [前驱, 后继]；下标 = 节点编号；dlnk[0] 是哨兵
    m    []node            // 预分配节点池，node{k, v, expireAt}
    hmap map[string]uint16 // key → 节点编号
    last uint16            // 已用节点数
}
```

- 哨兵 `dlnk[0][n]` 是链表头（最新），`dlnk[0][p]` 是链表尾（最旧）；
- 所有指针都是 `uint16` 下标，节点池创建时一次性分配，不再逐条 new；
- 节点数达到 `len(m)` 时，直接覆写尾部节点并复用其槽位（`store/lru2.go:259-270`）；
- `expireAt = 0` 兼作"已删除"标记；`adjust(idx, f, t)` 用四个赋值完成节点摘链/挂链（`store/lru2.go:320-331`）。

#### 关键行为

- **`Set` / `SetWithExpiration`**：计算 `expireAt = Now() + expiration.Nanoseconds()`，然后**只写入 L1**（`store/lru2.go:97-113`）。`Set` 传入 `9999999999999999` 纳秒（约 115 天）模拟"永不过期"。
- **`Get`**：
  1. 先 `L1.del(key)`；命中且未过期 → 写入 L2 并返回（完成晋升）；
  2. L1 未命中 → `L2.get(key)`；命中且未过期 → 返回，并在 L2 内部刷新顺序；
  3. 两级都未命中或已过期 → 返回 `nil, false`（`store/lru2.go:53-91`）。
- **淘汰**：L1、L2 满时均在各自 `put` 内按链表尾部淘汰，不存在 LRU 的全局 `usedBytes` 预算。
- **过期与后台清理**：`Now()` 用原子变量维护粗时钟（`store/lru2.go:185-202`），每秒用 `time.Now()` 校准一次、中间按 100ms 步进；`cleanupLoop` 逐桶 `walk` 两级缓存收集过期 key 后统一 `delete`（`store/lru2.go:366-403`）。
- **并发**：读、写、删、清理都先按 key 取 `locks[idx]`，同一桶串行、不同桶并行。`Clear` / `Len` 需要遍历所有桶。

#### 优缺点

优点：抗扫描污染；分桶降低锁竞争；零逐节点分配、内存连续，对 GC 和 CPU cache 友好；粗时钟降低时间调用成本。

局限：代码复杂、调试成本高；按条数而非字节淘汰，大 value 场景内存不可控；`uint16` 下标导致单桶上限 65535；`del` 只置墓碑不从 `hmap` 删除，可能出现同 key 两级共存与计数偏差。

### 2.4 方案对比

| 维度 | LRU | LRU-2 |
| --- | --- | --- |
| 核心思想 | 最近访问即热点 | 二次访问才认定为热点 |
| 淘汰依据 | 全局字节数 `usedBytes > maxBytes` | 每桶条数达到 `CapPerBucket` / `Level2Cap` |
| 缓存层数 | 1 | 2（L1 观察区 + L2 保护区） |
| 抗扫描污染 | 无 | 强：一次性数据只在 L1 内滚动 |
| 并发粒度 | 全局一把 `RWMutex` | `BucketCount` 把独立 `Mutex` |
| 数据结构 | `container/list` + `map[string]*Element` | 预分配 `[]node` + `uint16` 下标双向链表 |
| 每次写入分配 | 每节点 2 次左右堆分配 | 0（满时复用尾部槽位） |
| 时间获取 | `time.Now()` | 原子粗时钟 `Now()` |
| 配置参数 | `MaxBytes` | `BucketCount` / `CapPerBucket` / `Level2Cap` |
| 代码复杂度 | 低 | 高 |
| 适用场景 | value 大小差异大、内存需精确控制、流量平稳 | 高并发、存在批量扫描 / 爬虫 / 冷热明显 |

### 2.5 实测与已知偏差

执行 `go test ./store/...`（Go 1.26.4）时，有两个 LRU-2 测试失败：

| 测试 | 现象 | 原因 |
| --- | --- | --- |
| `TestLRU2StoreLRUEviction` | `key1` 被 Set 挤出 L1 后 `Get` 返回 false | 测试注释期望"淘汰到二级缓存"，但 `cache.put` 满时只调用 `onEvicted` 并覆写尾部槽位（`store/lru2.go:259-270`），没有做 L1→L2 降级（demotion） |
| `TestLRU2StoreHitRatio` | 命中率 0.40，测试期望 0.25~0.35 | 50 个 key 写入后只有 40 个留在缓存，其余被直接丢弃；期望区间与当前淘汰行为不匹配 |

其他值得留意的点：

1. L1 命中晋升时 `del` 只把 `expireAt` 置 0 并移到链表尾部，**没有从 `hmap` 删除 key**（`store/lru2.go:300-309`），墓碑会长期占槽位；同一 key 再次 `Set` 时会在 L1 复活，可能与 L2 中的副本共存。
2. 默认配置 `CapPerBucket=512`、`Level2Cap=256`（`cache.go:41-42`）导致"保护区比观察区还小"，与 LRU-2 的设计直觉相反；通常应让 `Level2Cap` 明显大于 `CapPerBucket`。
3. `Set` 使用约 115 天的大数模拟永久 TTL，并非真正永不过期。
4. LRU 的 `GetWithExpiration` 在 `RLock` 内调用 `MoveToBack`，存在并发写共享数据的风险。

---

## 三、流程

### 3.1 LRU 读流程

```mermaid
flowchart TD
    A["Get key"] --> B["RLock: 查 items"]
    B -->|未找到| C["返回 false"]
    B -->|找到| D{"expires 中已过期?"}
    D -->|是| E["异步 go Delete key<br/>返回 false"]
    D -->|否| F["取值，释放 RLock"]
    F --> G["加 Lock，二次确认 key 仍在"]
    G --> H["MoveToBack 刷到热端<br/>释放 Lock"]
    H --> I["返回 value, true"]
```

### 3.2 LRU 写与淘汰流程

```mermaid
flowchart TD
    A["Set / SetWithExpiration"] --> B{"value == nil?"}
    B -->|是| C["Delete key"]
    B -->|否| D["加 Lock"]
    D --> E{"expiration > 0?"}
    E -->|是| F["expires key = now + expiration"]
    E -->|否| G["删除 expires key"]
    F --> H{"key 已存在?"}
    G --> H
    H -->|是| I["usedBytes += 新旧 Len 差<br/>更新 value，MoveToBack"]
    H -->|否| J["PushBack 新节点<br/>usedBytes += len key + value.Len"]
    I --> K["evict"]
    J --> K
    K --> L["先扫 expires 删除所有过期项"]
    L --> M{"usedBytes > maxBytes 且链表非空?"}
    M -->|是| N["淘汰 list.Front 最冷节点<br/>回调 onEvicted"]
    N --> M
    M -->|否| O["释放 Lock，结束"]
    C --> P["结束"]
```

### 3.3 LRU-2 数据状态迁移（核心思想）

```mermaid
flowchart LR
    A["新建 key<br/>Set"] --> B["L1 观察区<br/>新数据 / 扫描数据"]
    B -->|"L1 命中一次<br/>晋升 put 到 L2"| C["L2 保护区<br/>确认为热点"]
    C -->|"L2 命中<br/>仅在 L2 内刷新顺序"| C
    B -->|"L1 满<br/>淘汰尾部最旧"| D["彻底移除<br/>回调 onEvicted"]
    C -->|"L2 满<br/>淘汰尾部最旧"| D
    E["Delete / 过期清理"] --> D
```

注意：当前实现中 L1 淘汰时**没有降级到 L2**，而是直接移除；这与 `TestLRU2StoreLRUEviction` 注释里的期望不同（见 2.5 节）。

### 3.4 LRU-2 读流程

```mermaid
flowchart TD
    A["Get key"] --> B["idx = hashBKRD key & mask<br/>locks idx.Lock"]
    B --> C["currentTime = Now"]
    C --> D["L1.del key<br/>置墓碑并移到尾部"]
    D --> E{"L1 命中?"}
    E -->|是| F{"expireAt 有效?"}
    F -->|"过期"| G["delete key, idx<br/>两级都删"]
    F -->|"有效"| H["L2.put key, value, expireAt<br/>晋升为热点"]
    H --> I["返回 value, true"]
    E -->|否| J["L2._get key<br/>命中则刷新到 L2 头部"]
    J --> K{"L2 命中且未过期?"}
    K -->|是| I
    K -->|否| L["返回 nil, false<br/>触发上层回源"]
    G --> L
    I --> M["defer unlock 释放桶锁"]
    L --> M
```

### 3.5 LRU-2 写流程与缓存满时的处理

```mermaid
flowchart TD
    A["SetWithExpiration key, value, expiration"] --> B["expireAt = Now + expiration 纳秒"]
    B --> C["Set 走默认约 115 天"]
    C --> D["idx = hashBKRD key & mask<br/>locks idx.Lock"]
    D --> E["caches idx 0 .put<br/>只写 L1"]
    E --> F{"key 已在 L1?"}
    F -->|是| G["覆盖 value / expireAt<br/>adjust 到链表头"]
    F -->|否| H{"last == 容量?"}
    H -->|"未满"| I["last++，占用新槽位<br/>挂到链表头"]
    H -->|"已满"| J["取 dlnk 0 p 尾部节点<br/>回调 onEvicted<br/>从 hmap 删除旧 key<br/>原地覆写并 adjust 到头"]
    G --> K["defer unlock，结束"]
    I --> K
    J --> K
```

### 3.6 后台过期清理（两者共同）

```mermaid
flowchart TD
    A["cleanupTicker 触发"] --> B["LRU: 全局 Lock → evict → Unlock"]
    A --> C["LRU-2: 逐桶遍历"]
    C --> D["locks i .Lock"]
    D --> E["walk L1 与 L2<br/>收集 currentTime >= expireAt 的 key"]
    E --> F["逐个 delete key, i<br/>去重后两级都删"]
    F --> G["locks i .Unlock"]
    G --> C
```

---

## 四、选型建议

| 场景 | 建议 |
| --- | --- |
| value 大小差异大，需要严格控制内存 | LRU（`MaxBytes` 按字节淘汰） |
| 流量平稳、缓存数据量小、追求代码可维护 | LRU |
| 高并发读、存在批量扫描 / 爬虫 / 冷数据预热 | LRU-2 |
| 选择 LRU-2 时 | 建议 `Level2Cap` ≥ 2 × `CapPerBucket`，并先修复 2.5 节列出的淘汰降级与墓碑问题 |
