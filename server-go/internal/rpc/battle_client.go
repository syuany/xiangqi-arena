package rpc

import "context"

// BattleClient 封装 Go 服务调用 C++ BattleService 的 gRPC 客户端。
// 执行 `make proto` 后在此包装 internalpb.BattleServiceClient。
type BattleClient struct {
	target string
}

func NewBattleClient(target string) *BattleClient {
	return &BattleClient{target: target}
}

func (c *BattleClient) Target() string {
	return c.target
}

func (c *BattleClient) HealthCheck(ctx context.Context) error {
	// TODO: 建立 grpc.NewClient(c.target) 并校验连接状态
	_ = ctx
	return nil
}
