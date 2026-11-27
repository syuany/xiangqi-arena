package gateway

import (
	"encoding/json"
	"time"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/rpc"
)

// WebSocket 业务指令集（与 proto/client/envelope.proto 对齐）。
const (
	// CmdLoginReq 请求登录或使用 JWT 恢复身份。
	CmdLoginReq uint32 = 101
	// CmdLoginResp 返回登录身份、JWT、ELO 与活跃房间信息。
	CmdLoginResp uint32 = 102
	// CmdHeartbeatReq 客户端心跳保活请求。
	CmdHeartbeatReq uint32 = 103
	// CmdHeartbeatResp 服务端心跳响应。
	CmdHeartbeatResp uint32 = 104
	// CmdKickOutNotify 顶号踢人通知。
	CmdKickOutNotify uint32 = 105

	// CmdMatchStartReq 请求加入 ELO 动态扩圈匹配队列。
	CmdMatchStartReq uint32 = 201
	// CmdMatchStartResp 确认已进入匹配队列。
	CmdMatchStartResp uint32 = 202
	// CmdMatchCancelReq 请求取消当前匹配排队。
	CmdMatchCancelReq uint32 = 203
	// CmdMatchCancelResp 确认取消匹配结果。
	CmdMatchCancelResp uint32 = 204
	// CmdMatchFoundNotify 匹配成功通知（含房间号、执子阵营与对手信息）。
	CmdMatchFoundNotify uint32 = 205

	// CmdChatSendReq 发送世界频道或房间频道聊天消息。
	CmdChatSendReq uint32 = 210
	// CmdChatBroadcast 广播脱敏后的世界/房间聊天消息。
	CmdChatBroadcast uint32 = 211

	// CmdLeaderboardReq 请求查询 ELO 排行榜与自身排名。
	CmdLeaderboardReq uint32 = 220
	// CmdLeaderboardResp 返回 ELO 排行榜列表与自身排名。
	CmdLeaderboardResp uint32 = 221

	// CmdRoomCreateReq 手动创建对局房间（执红）。
	CmdRoomCreateReq uint32 = 300
	// CmdRoomJoinReq 手动加入已有房间（执黑）。
	CmdRoomJoinReq uint32 = 301
	// CmdRoomSnapshotNotify 推送权威脱敏房间快照。
	CmdRoomSnapshotNotify uint32 = 302
	// CmdMoveReq 提交走子请求。
	CmdMoveReq uint32 = 303
	// CmdMoveBroadcast 广播合法走子结果与最新脱敏快照。
	CmdMoveBroadcast uint32 = 304
	// CmdResignReq 提交认输请求。
	CmdResignReq uint32 = 305
	// CmdGameOverNotify 推送终局结算通知（含 ELO 增减量）。
	CmdGameOverNotify uint32 = 308
	// CmdRoomSnapshotReq 主动拉取房间最新脱敏快照。
	CmdRoomSnapshotReq uint32 = 309
)

// 统一错误码（与 proto/common/types.proto 对齐）。
const (
	// ErrOK 表示成功。
	ErrOK int32 = 0
	// ErrInternal 表示服务端内部错误。
	ErrInternal int32 = 1000
	// ErrInvalidParam 表示请求参数非法。
	ErrInvalidParam int32 = 1001
	// ErrUnauthorized 表示未登录、JWT 校验失败或无权限访问目标资源。
	ErrUnauthorized int32 = 1002
	// ErrDuplicateLogin 表示同账号异地登录触发顶号踢人。
	ErrDuplicateLogin int32 = 1003
	// ErrAlreadyInMatch 表示玩家已在匹配队列中。
	ErrAlreadyInMatch int32 = 2001
	// ErrAlreadyInRoom 表示玩家已处于活跃房间中。
	ErrAlreadyInRoom int32 = 2002
	// ErrRoomNotFound 表示目标房间不存在。
	ErrRoomNotFound int32 = 2003
	// ErrNotYourTurn 表示当前未轮到该玩家行棋。
	ErrNotYourTurn int32 = 2004
	// ErrIllegalMove 表示走法不合法。
	ErrIllegalMove int32 = 2005
	// ErrGameAlreadyOver 表示对局已结束。
	ErrGameAlreadyOver int32 = 2006
)

// Envelope 是 WebSocket JSON 封包统一外层结构。
type Envelope struct {
	Cmd         uint32          `json:"cmd"`
	Seq         uint64          `json:"seq,omitempty"`
	TimestampMs int64           `json:"timestamp_ms"`
	Code        int32           `json:"code"`
	Message     string          `json:"message,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

// MarshalEnvelope 将指定指令号、错误码与业务载荷编码为 JSON 帧字节。
func MarshalEnvelope(cmd uint32, seq uint64, code int32, msg string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	env := Envelope{
		Cmd:         cmd,
		Seq:         seq,
		TimestampMs: time.Now().UnixMilli(),
		Code:        code,
		Message:     msg,
		Payload:     raw,
	}
	return json.Marshal(env)
}

// LoginReq 表示登录或 JWT 令牌恢复请求。
type LoginReq struct {
	Token    string `json:"token,omitempty"`
	UID      int64  `json:"uid,omitempty"`
	Nickname string `json:"nickname,omitempty"`
}

// LoginResp 表示登录成功响应，返回身份、JWT 令牌、ELO 战绩与活跃房间号。
type LoginResp struct {
	UID       int64  `json:"uid"`
	Nickname  string `json:"nickname"`
	Token     string `json:"token"`
	ELO       int32  `json:"elo"`
	RankTitle string `json:"rank_title"`
	Wins      int32  `json:"wins"`
	Losses    int32  `json:"losses"`
	RoomID    string `json:"room_id,omitempty"`
}

// HeartbeatResp 表示心跳响应载荷。
type HeartbeatResp struct {
	ServerTimeMs int64 `json:"server_time_ms"`
}

// KickOutNotify 表示顶号踢人通知载荷。
type KickOutNotify struct {
	Reason string `json:"reason"`
}

// MatchStartReq 表示发起在线匹配请求。
type MatchStartReq struct {
	Mode rpc.GameMode `json:"mode,omitempty"`
}

// MatchStartResp 表示进入匹配队列响应。
type MatchStartResp struct {
	EstimatedWaitSec int32 `json:"estimated_wait_sec"`
	QueueSize        int   `json:"queue_size"`
}

// MatchCancelReq 表示取消匹配请求。
type MatchCancelReq struct{}

// MatchCancelResp 表示取消匹配结果响应。
type MatchCancelResp struct {
	Cancelled bool `json:"cancelled"`
}

// MatchOpponent 表示匹配通知中展示的对手公开信息。
type MatchOpponent struct {
	UID       int64  `json:"uid"`
	Nickname  string `json:"nickname"`
	ELO       int32  `json:"elo"`
	RankTitle string `json:"rank_title"`
	IsBot     bool   `json:"is_bot"`
}

// MatchFoundNotify 表示撮合成功并创建房间后的服务端主动推送。
type MatchFoundNotify struct {
	RoomID   string        `json:"room_id"`
	MatchID  string        `json:"match_id"`
	Mode     rpc.GameMode  `json:"mode"`
	YourSide rpc.Side      `json:"your_side"`
	Opponent MatchOpponent `json:"opponent"`
}

// ChatSendReq 表示发送聊天消息请求。
type ChatSendReq struct {
	Channel int32  `json:"channel"`
	RoomID  string `json:"room_id,omitempty"`
	Content string `json:"content"`
}

// LeaderboardReq 表示排行榜查询请求。
type LeaderboardReq struct {
	Mode rpc.GameMode `json:"mode,omitempty"`
	TopN int          `json:"top_n,omitempty"`
}

// LeaderboardResp 表示排行榜查询响应。
type LeaderboardResp struct {
	Entries  []lobby.LeaderboardEntry `json:"entries"`
	SelfRank int32                    `json:"self_rank"`
}

// RoomCreateReq 表示手动创建房间请求。
type RoomCreateReq struct {
	RoomID        string       `json:"room_id,omitempty"`
	Mode          rpc.GameMode `json:"mode,omitempty"`
	StepTimeoutMs int64        `json:"step_timeout_ms,omitempty"`
}

// RoomJoinReq 表示手动加入房间请求。
type RoomJoinReq struct {
	RoomID string `json:"room_id"`
}

// RoomSnapshotReq 表示主动拉取脱敏快照请求。
type RoomSnapshotReq struct {
	RoomID string `json:"room_id"`
}

// MoveReq 表示走子请求。
type MoveReq struct {
	RoomID string       `json:"room_id"`
	From   rpc.Position `json:"from"`
	To     rpc.Position `json:"to"`
}

// MoveBroadcast 表示合法走子广播。
type MoveBroadcast struct {
	RoomID        string            `json:"room_id"`
	ActorUID      int64             `json:"actor_uid"`
	Move          rpc.Move          `json:"move"`
	Revealed      bool              `json:"revealed"`
	RevealedPiece rpc.PieceType     `json:"revealed_piece"`
	Captured      bool              `json:"captured"`
	CapturedPiece rpc.PieceType     `json:"captured_piece"`
	IsCheck       bool              `json:"is_check"`
	Snapshot      *rpc.RoomSnapshot `json:"snapshot"`
}

// ResignReq 表示认输请求。
type ResignReq struct {
	RoomID string `json:"room_id"`
}

// GameOverNotify 表示终局推送载荷，包含胜负原因与幂等结算后的双方 ELO 增减量。
type GameOverNotify struct {
	RoomID        string             `json:"room_id"`
	MatchID       string             `json:"match_id"`
	RedUID        int64              `json:"red_uid"`
	BlackUID      int64              `json:"black_uid"`
	Winner        rpc.Side           `json:"winner"`
	Reason        rpc.GameOverReason `json:"reason"`
	RedELODelta   int32              `json:"red_elo_delta"`
	BlackELODelta int32              `json:"black_elo_delta"`
	RedELO        int32              `json:"red_elo,omitempty"`
	BlackELO      int32              `json:"black_elo,omitempty"`
}
