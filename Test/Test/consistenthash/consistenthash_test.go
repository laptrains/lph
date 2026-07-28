package consistenthash

import (
	"fmt"
	"hash/crc32"
	"strconv"
	"testing"
)

// 验证 1：分布均匀性——3 节点、10000 key，每个节点应接近 1/3
func TestDistribution(t *testing.T) {
	m := NewMap(200, nil) // 每个真实节点 50 个虚拟节点
	m.Add("A")
	m.Add("B")
	m.Add("C")

	counts := map[string]int{}
	const N = 10000
	for i := 0; i < N; i++ {
		node := m.Get("key-" + strconv.Itoa(i))
		counts[node]++
	}

	t.Logf("=== 分布情况（理想每个约 %d）===", N/3)
	for _, node := range []string{"A", "B", "C"} {
		ratio := float64(counts[node]) / float64(N) * 100
		t.Logf("节点 %s: %d 个 key (%.1f%%)", node, counts[node], ratio)
	}
}

// 验证 2（高光）：加节点后的迁移量——一致性哈希 vs 取模
func TestMigration(t *testing.T) {
	const N = 10000

	// ---- 一致性哈希：3 节点 → 加到 4 节点 ----
	m := NewMap(50, nil)
	m.Add("A")
	m.Add("B")
	m.Add("C")

	before := make(map[string]string, N)
	for i := 0; i < N; i++ {
		k := "key-" + strconv.Itoa(i)
		before[k] = m.Get(k)
	}

	m.Add("D") // 加第 4 个节点

	moved := 0
	for i := 0; i < N; i++ {
		k := "key-" + strconv.Itoa(i)
		if m.Get(k) != before[k] {
			moved++ // 归属变了 = 需要迁移
		}
	}

	// ---- 取模法对比：% 3 → % 4 ----
	modMoved := 0
	for i := 0; i < N; i++ {
		k := "key-" + strconv.Itoa(i)
		h := crc32.ChecksumIEEE([]byte(k))
		if h%3 != h%4 {
			modMoved++
		}
	}

	fmt.Printf("\n=== 加 1 个节点后的迁移量（共 %d 个 key）===\n", N)
	fmt.Printf("一致性哈希: 迁移 %d 个 (%.1f%%)  ← 理论约 1/4=25%%\n",
		moved, float64(moved)/float64(N)*100)
	fmt.Printf("取模法    : 迁移 %d 个 (%.1f%%)  ← 灾难，几乎全动\n",
		modMoved, float64(modMoved)/float64(N)*100)
}
