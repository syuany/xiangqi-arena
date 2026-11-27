package shop

import "context"

// BuyRequest 皮肤兑换请求（要求客户端提供幂等订单号）。
type BuyRequest struct {
	UID           int64
	SkinID        int64
	ClientOrderNo string
}

// Service 实现积分商城兑换与换肤逻辑：
// 1. Redis 分布式锁 (lock:shop:{uid}) 防止并发连点；
// 2. MySQL 事务条件扣减: UPDATE user_wallets SET points = points - ? WHERE uid = ? AND points >= ?;
// 3. shop_orders.order_no 唯一索引保证幂等；
// 4. 换肤成功后刷新 Redis 缓存 user:skin:{uid}。
type Service struct {
	// TODO: 注入 *sql.DB 与 *redis.Client
}

// NewService 创建商城服务实例。
func NewService() *Service {
	return &Service{}
}

// BuySkin 以幂等方式校验积分并兑换指定皮肤。
func (s *Service) BuySkin(ctx context.Context, req BuyRequest) error {
	// TODO: 实现分布式锁 + 事务幂等扣积分 + 写入 user_inventory
	_ = ctx
	_ = req
	return nil
}

// EquipSkin 校验背包归属并装备指定皮肤。
func (s *Service) EquipSkin(ctx context.Context, uid, skinID int64) error {
	// TODO: 校验背包归属 -> 更新装备状态 -> 同步 Redis 缓存
	_ = ctx
	_ = uid
	_ = skinID
	return nil
}
