项目启动
1.进入项目根目录D:\go-workspace\Test
2.在根目录创建两个终端实例如下
终端 1（节点 B，只服务）：

powershell
cd D:\go-workspace\Test
go run . -port 8002
终端 2（节点 A，发起查询）：

powershell
cd D:\go-workspace\Test
go run . -port 8001 -query

3.怎么看结果（关键！这就是北极星）
一致性哈希会把 3 个 key 分给两个节点。重点看跨节点那一次：
假设 Tom 被哈希分给了 B（8002），你会看到：

终端 2 (A)：[localhost:8001] get Tom = 630        ← A 拿到了值
终端 1 (B)：[localhost:8002] >>> 本地回源查 DB: key=Tom   ← 但查 DB 的是 B！
A 自己没查 DB，值却拿到了 —— 这个值是 A 通过 gRPC 从 B 要过来的。 这就是分布式缓存跑通的铁证：

归 A 自己的 key（如某个 self=true 的）→ A 终端自己打印"回源查 DB"。
归 B 的 key → B 终端打印"回源查 DB"，A 终端只打印结果值。
