package consistenthash

import (
	"fmt"
	"math"
	"math/rand"
	"sync/atomic"
	"testing"
)

func newTestMap(cfg *Config, nodes []string) *Map {
	m := &Map{
		config:       cfg,
		hashMap:      make(map[int]string),
		nodeReplicas: make(map[string]int),
		nodeCounts:   make(map[string]int64),
	}
	for _, node := range nodes {
		if err := m.Add(node); err != nil {
			panic(err)
		}
	}
	return m
}

func randomKeys(n int) []string {
	r := rand.New(rand.NewSource(42))
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("key-%016x", r.Uint64())
	}
	return keys
}

func measureDistribution(m *Map, keys []string) (counts map[string]int, maxDev float64, cv float64) {
	counts = make(map[string]int)
	for _, key := range keys {
		counts[m.Get(key)]++
	}

	expected := float64(len(keys)) / float64(len(counts))
	var sumSq float64
	for _, count := range counts {
		dev := math.Abs(float64(count) - expected)
		if dev > maxDev {
			maxDev = dev
		}
		sumSq += dev * dev
	}

	return counts, maxDev / expected, math.Sqrt(sumSq/float64(len(counts))) / expected
}

func ringShareCV(m *Map) float64 {
	shares := make(map[string]float64)
	for i, hash := range m.keys {
		next := m.keys[(i+1)%len(m.keys)]
		gap := next - hash
		if gap < 0 {
			gap += 1 << 32
		}
		shares[m.hashMap[hash]] += float64(gap)
	}
	expected := 4294967296.0 / float64(len(shares))
	var sumSq float64
	for _, share := range shares {
		sumSq += (share - expected) * (share - expected)
	}
	return math.Sqrt(sumSq/float64(len(shares))) / expected
}

// TestVirtualNodeDistribution 验证虚拟节点数量对 key 分布均匀度的影响：
// 虚拟节点越多，各节点分到的 key 数变异系数（CV）越小；
// 并断言默认虚拟节点数下 CV 和最大偏差都处于可接受范围内。
func TestVirtualNodeDistribution(t *testing.T) {
	const nodeNum = 10
	const keyNum = 20000

	nodes := make([]string, nodeNum)
	for i := range nodes {
		nodes[i] = fmt.Sprintf("node-%02d", i)
	}
	keys := randomKeys(keyNum)

	cvByReplicas := make(map[int]float64)
	maxDevByReplicas := make(map[int]float64)
	for _, replicas := range []int{1, 50, 160, 200} {
		cfg := *DefaultConfig
		cfg.DefaultReplicas = replicas
		m := newTestMap(&cfg, nodes)
		counts, maxDev, cv := measureDistribution(m, keys)
		cvByReplicas[replicas] = cv
		maxDevByReplicas[replicas] = maxDev
		t.Logf("每节点 %3d 个虚拟节点: 最大偏差 %5.1f%%, 变异系数 %5.1f%%, 环占比CV %5.1f%%, 各节点 key 数 %v",
			replicas, maxDev*100, cv*100, ringShareCV(m)*100, counts)
	}

	if cvByReplicas[50] >= cvByReplicas[1]/2 {
		t.Errorf("50 个虚拟节点未显著改善分布：CV 从 %.3f 降到 %.3f", cvByReplicas[1], cvByReplicas[50])
	}
	if cvByReplicas[200] >= cvByReplicas[50] {
		t.Errorf("增加到 200 个虚拟节点后分布没有继续改善：CV 从 %.3f 变为 %.3f", cvByReplicas[50], cvByReplicas[200])
	}
	if cvByReplicas[DefaultConfig.DefaultReplicas] >= 0.12 {
		t.Errorf("默认 %d 个虚拟节点下变异系数 %.1f%% 超过 12%%", DefaultConfig.DefaultReplicas, cvByReplicas[DefaultConfig.DefaultReplicas]*100)
	}
	if maxDevByReplicas[DefaultConfig.DefaultReplicas] >= 0.20 {
		t.Errorf("默认 %d 个虚拟节点下最大偏差 %.1f%% 超过 20%%", DefaultConfig.DefaultReplicas, maxDevByReplicas[DefaultConfig.DefaultReplicas]*100)
	}
}

// TestRebalanceKeepsRingValid 验证自动 rebalance 之后哈希环的内部一致性：
// 各节点虚拟节点数在 [MinReplicas, MaxReplicas] 内、环长度等于虚拟节点总数、
// 请求计数被重置，且 rebalance 后所有 key 仍能命中真实存在的节点。
func TestRebalanceKeepsRingValid(t *testing.T) {
	nodes := []string{"node-a", "node-b", "node-c", "node-d"}
	m := newTestMap(DefaultConfig, nodes)

	m.countMu.Lock()
	m.nodeCounts["node-a"] = 9000
	m.nodeCounts["node-b"] = 400
	m.nodeCounts["node-c"] = 300
	m.nodeCounts["node-d"] = 300
	m.countMu.Unlock()
	atomic.StoreInt64(&m.totalRequests, 10000)

	m.checkAndRebalance()

	replicaSum := 0
	for _, node := range nodes {
		replicas := m.nodeReplicas[node]
		if replicas < DefaultConfig.MinReplicas || replicas > DefaultConfig.MaxReplicas {
			t.Errorf("节点 %s 的虚拟节点数 %d 超出 [%d, %d]", node, replicas, DefaultConfig.MinReplicas, DefaultConfig.MaxReplicas)
		}
		if m.nodeCounts[node] != 0 {
			t.Errorf("节点 %s 的计数未重置: %d", node, m.nodeCounts[node])
		}
		replicaSum += replicas
	}
	if len(m.keys) != replicaSum {
		t.Errorf("哈希环长度 %d 与虚拟节点总数 %d 不一致", len(m.keys), replicaSum)
	}
	if atomic.LoadInt64(&m.totalRequests) != 0 {
		t.Errorf("总请求数未重置: %d", m.totalRequests)
	}

	for i := 0; i < 1000; i++ {
		node := m.Get(fmt.Sprintf("key-%04d", i))
		if node == "" {
			t.Fatalf("key-%04d 未命中任何节点", i)
		}
		if _, ok := m.nodeReplicas[node]; !ok {
			t.Fatalf("key-%04d 命中了不存在的节点 %s", i, node)
		}
	}
}
