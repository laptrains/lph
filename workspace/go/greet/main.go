package main

import (
	"bytes"
	"fmt"
	"net/http"
	"sync"
	"time"
)

func main() {
	// 压测配置
	url := "http://localhost:8080/api/auth/register" // 目标接口
	concurrency := 50                                // 并发协程数
	requestPerGoroutine := 20                        // 每个协程的请求次数

	// 模拟注册请求的JSON体（根据你的接口实际参数调整）
	requestBody := []byte(`{
		"username": "test_user_{{rand}}",
		"password": "test_pass123",
		"email": "test_{{rand}}@example.com"
	}`)

	wg := sync.WaitGroup{}
	start := time.Now()

	// 统计指标
	var (
		successCount int
		failCount    int
		mu           sync.Mutex // 保护计数的互斥锁
	)

	// 启动并发压测
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(goroutineID int) {
			defer wg.Done()

			// 每个协程循环发送请求
			for j := 0; j < requestPerGoroutine; j++ {
				// 替换请求体中的随机标识（避免用户名重复）
				randStr := fmt.Sprintf("%d_%d_%d", goroutineID, j, time.Now().UnixNano())
				body := bytes.ReplaceAll(requestBody, []byte("{{rand}}"), []byte(randStr))

				// 构造POST请求
				req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
				if err != nil {
					fmt.Printf("协程%d 第%d次请求：构造请求失败 %v\n", goroutineID, j+1, err)
					mu.Lock()
					failCount++
					mu.Unlock()
					continue
				}

				// 设置请求头（根据接口要求调整，通常JSON接口需要这个）
				req.Header.Set("Content-Type", "application/json; charset=utf-8")

				// 发送请求
				client := &http.Client{Timeout: 10 * time.Second} // 设置超时时间
				resp, err := client.Do(req)
				if err != nil {
					fmt.Printf("协程%d 第%d次请求：发送失败 %v\n", goroutineID, j+1, err)
					mu.Lock()
					failCount++
					mu.Unlock()
					continue
				}

				// 必须关闭响应体，避免内存泄漏
				defer resp.Body.Close()

				// 检查响应状态码（2xx 视为成功）
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					mu.Lock()
					successCount++
					mu.Unlock()
					// 可选：打印成功日志（压测时建议关闭，减少IO开销）
					// fmt.Printf("协程%d 第%d次请求：成功，状态码 %d\n", goroutineID, j+1, resp.StatusCode)
				} else {
					fmt.Printf("协程%d 第%d次请求：失败，状态码 %d\n", goroutineID, j+1, resp.StatusCode)
					mu.Lock()
					failCount++
					mu.Unlock()
				}
			}
		}(i)
	}

	// 等待所有协程完成
	wg.Wait()

	// 计算压测结果
	cost := time.Since(start)
	totalReq := concurrency * requestPerGoroutine
	qps := float64(totalReq) / cost.Seconds()
	successRate := float64(successCount) / float64(totalReq) * 100

	// 输出压测报告
	fmt.Println("==================== 压测结果 ====================")
	fmt.Printf("总请求数: %d\n", totalReq)
	fmt.Printf("成功请求数: %d\n", successCount)
	fmt.Printf("失败请求数: %d\n", failCount)
	fmt.Printf("成功率: %.2f%%\n", successRate)
	fmt.Printf("总耗时: %v\n", cost)
	fmt.Printf("QPS: %.2f\n", qps)
}
