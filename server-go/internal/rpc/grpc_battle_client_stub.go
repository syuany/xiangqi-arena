//go:build !grpcproto

package rpc

import (
	"context"
	"errors"
)

var errGRPCProtoDisabled = errors.New("gRPC proto stubs not enabled; run `make proto` on Linux and build with `-tags grpcproto`")

// GRPCBattleClient 在未执行 `make proto` 的默认构建下提供安全占位实现，
// 保持跨平台编译与 `cmd/match` 兼容；Linux 生产环境加上 `-tags grpcproto` 自动启用真实 gRPC 客户端。
type GRPCBattleClient struct {
	target   string
	eventsCh chan RoomEvent
}

func NewBattleClient(target string) *GRPCBattleClient {
	return NewGRPCBattleClient(target)
}

func NewGRPCBattleClient(target string) *GRPCBattleClient {
	return &GRPCBattleClient{
		target:   target,
		eventsCh: make(chan RoomEvent),
	}
}

func (c *GRPCBattleClient) Target() string {
	return c.target
}

func (c *GRPCBattleClient) HealthCheck(ctx context.Context) error {
	_ = ctx
	return errGRPCProtoDisabled
}

func (c *GRPCBattleClient) CreateRoom(ctx context.Context, params CreateRoomParams) (*RoomSnapshot, error) {
	_, _ = ctx, params
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) JoinRoom(ctx context.Context, roomID string, uid int64, nickname string) (*RoomSnapshot, error) {
	_, _, _, _ = ctx, roomID, uid, nickname
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) GetSnapshot(ctx context.Context, roomID string, viewerUID int64) (*RoomSnapshot, error) {
	_, _, _ = ctx, roomID, viewerUID
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) SubmitMove(ctx context.Context, roomID string, uid int64, move Move) (*MoveOutcome, error) {
	_, _, _, _ = ctx, roomID, uid, move
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) UndoMove(ctx context.Context, roomID string, uid int64, steps int32) (*RoomSnapshot, error) {
	_, _, _, _ = ctx, roomID, uid, steps
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) Resign(ctx context.Context, roomID string, uid int64) (*GameOverInfo, error) {
	_, _, _ = ctx, roomID, uid
	return nil, errGRPCProtoDisabled
}

func (c *GRPCBattleClient) UpdatePresence(ctx context.Context, roomID string, uid int64, online bool) error {
	_, _, _, _ = ctx, roomID, uid, online
	return errGRPCProtoDisabled
}

func (c *GRPCBattleClient) RemoveRoom(ctx context.Context, roomID string) error {
	_, _ = ctx, roomID
	return errGRPCProtoDisabled
}

func (c *GRPCBattleClient) Events() <-chan RoomEvent {
	return c.eventsCh
}

func (c *GRPCBattleClient) Close() error {
	return nil
}
