package main

import (
	"flag"
	"log"
	"time"
)

// 并发 WebSocket 压测机器人集群骨架（第 6 周 Linux 压测使用）。
// 模拟流程：连接 Gateway -> 登录 -> 发起匹配 -> 高频走子 & 发聊天 -> 统计 QPS 与 P99 延迟。
func main() {
	wsURL := flag.String("url", "ws://127.0.0.1:8080/ws", "gateway websocket endpoint")
	bots := flag.Int("bots", 1000, "number of concurrent virtual players")
	duration := flag.Duration("duration", 60*time.Second, "load test duration")
	flag.Parse()

	log.Printf("[loadtest] target=%s bots=%d duration=%s", *wsURL, *bots, *duration)
	log.Println("[loadtest] TODO: implement bot goroutine swarm + latency histogram (P50/P95/P99)")
}
