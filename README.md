# KamaCache-Go

KamaCache-Go 是一个基于 Go 实现的分布式缓存系统，参考了 [groupcache](https://github.com/golang/groupcache) 的设计思想。

项目目标是帮助理解分布式缓存的核心机制：本地缓存淘汰、并发控制、缓存击穿防护、一致性哈希、节点间通信与服务发现。

---

## 特性

- **LRU 缓存淘汰**：基于 `container/list` 实现，支持按最大字节数限制内存使用。
- **过期时间**：支持为缓存项设置 TTL，并提供惰性删除 + 定期清理两种策略。
- **并发安全**：LRU 使用读写锁分离，`singleflight` 防止缓存击穿。
- **分布式能力**：
  - 一致性哈希实现 key 到节点的路由；
  - gRPC 作为节点间通信协议；
  - etcd 实现服务注册与发现。
- **零依赖启动**：核心模块不依赖外部服务，可单独学习与测试。

---

## 架构

```
┌─────────────────────────────────────────────────────────────┐
│                         Client                              │
└───────────────────────┬─────────────────────────────────────┘
                        │
┌───────────────────────▼─────────────────────────────────  ────┐
│                      Group                                  │
│  ┌─────────────┐   ┌───────────────┐   ┌─────────────────┐  │
│  │  Main Cache │   │   Hot Cache   │   │  Peer Picker    │  │
│  │  (LRU)      │   │   (LRU)       │   │  (Consistent    │  │
│  └──────┬──────┘   └───────┬───────┘   │   Hash)         │  │
│         │                  │           └─────────────────┘  │
│         └──────────────────┘                  │              │
│                   │                           │              │
│              singleflight                     │              │
│                   │                           │              │
│              Getter (回源)                    │              │
└───────────────────┼───────────────────────────┼──────────────┘
                    │                           │
        本地数据库 / 业务逻辑              gRPC 远端节点
                                            │
                                      etcd 服务发现
```

---

## 快速开始

### 安装

```bash
git clone https://github.com/kamacoder/KamaCache-Go.git
cd KamaCache-Go
go mod tidy
```

### 运行测试

```bash
go test ./...
```

### 本地缓存示例

```go
package main

import (
    "fmt"
    "github.com/KamaCache/kamacache-go/store"
)

type String string

func (s String) Len() int {
    return len(s)
}

func main() {
    s, _ := store.NewStore(store.LRU, store.Options{
        MaxBytes: 1024 * 1024, // 1 MB
    })

    _ = s.Set("name", String("kamacache"))

    v, ok := s.Get("name")
    fmt.Println(v, ok)
}
```

### 分布式示例

参考 [`example/`](./example) 目录下的完整示例，启动多个节点并通过 etcd 自动发现。

---

## 核心模块

| 模块 | 文件 | 说明 |
|------|------|------|
| 存储引擎 | `store/` | 定义 `Value`、`Store` 接口，提供 LRU 实现 |
| 防击穿 | `singleflight/` | 同一 key 并发只执行一次回源 |
| 数据视图 | `byteview.go` | 不可变字节视图，防止外部篡改缓存 |
| 缓存层 | `cache.go` | 组合 Store + 统计 + 过期策略 |
| 核心编排 | `group.go` | 缓存组，处理 Get/Set/Delete 主链路 |
| 一致性哈希 | `consistenthash/` | key 路由到节点的算法 |
| 通信协议 | `pb/` | gRPC proto 定义 |
| 客户端 | `client.go` | 向远端节点发起 gRPC 请求 |
| 服务端 | `server.go` | 接收 gRPC 请求并查本地缓存 |
| 节点选择 | `peers.go` | 一致性哈希 + 客户端管理 |
| 服务注册 | `registry/` | 基于 etcd 的服务注册与发现 |

---

## 学习路线

如果你是新手，建议按以下顺序学习：

1. `store/`：理解缓存底层如何存取和淘汰；
2. `singleflight/`：理解并发场景下如何避免重复回源；
3. `byteview.go`：理解缓存值的不可变性；
4. `cache.go` + `group.go`：理解如何把各模块拼成完整缓存系统；
5. `consistenthash/`、`pb/`、`client.go`、`server.go`、`peers.go`、`registry/`：理解分布式能力如何补齐。

每学完一个模块，建议先写测试跑通，再进入下一阶段。

---

## 贡献

欢迎提交 Issue 和 PR。

---

## 许可证

[MIT License](./LICENSE)
