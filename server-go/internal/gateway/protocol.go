package gateway

import (
	"encoding/json"
	"time"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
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
	// CmdUpdateProfileReq 更新玩家昵称或头像。
	CmdUpdateProfileReq uint32 = 107
	// CmdUpdateProfileResp 返回更新后的玩家昵称、头像与今日剩余改名次数。
	CmdUpdateProfileResp uint32 = 108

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
	// CmdChatHistoryNotify 同步房间近期聊天记录（用于刷新/重连后恢复对局聊天）。
	CmdChatHistoryNotify uint32 = 212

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
	// CmdGameOverNotify 推送终局结算通知（含 ELO 与积分奖励）。
	CmdGameOverNotify uint32 = 308
	// CmdRoomSnapshotReq 主动拉取房间最新脱敏快照。
	CmdRoomSnapshotReq uint32 = 309
	// CmdUndoReq 请求在人机对局中悔棋。
	CmdUndoReq uint32 = 310
	// CmdHintReq 请求 AI 分析当前局面并给出推荐走法。
	CmdHintReq uint32 = 311
	// CmdHintResp 返回 AI 推荐走法与胜率估计。
	CmdHintResp uint32 = 312
	// CmdDrawOfferReq 玩家在人机对局中请求和棋。
	CmdDrawOfferReq uint32 = 313
	// CmdDrawOfferResp 返回 AI 对和棋请求的评估结果。
	CmdDrawOfferResp uint32 = 314
	// CmdAnalyzeReq 请求只读 AI 分析复盘局面最优解。
	CmdAnalyzeReq uint32 = 315
	// CmdAnalyzeResp 返回复盘局面 AI 推荐走法与胜率估计。
	CmdAnalyzeResp uint32 = 316
	// CmdLeaveRoomReq 请求主动退出当前房间（人机进行中放弃不计入战绩）。
	CmdLeaveRoomReq uint32 = 317
	// CmdLeaveRoomResp 返回退出房间结果。
	CmdLeaveRoomResp uint32 = 318
	// CmdUseItemReq 请求使用背包中的消耗品道具（如改名卡）。
	CmdUseItemReq uint32 = 319
	// CmdUseItemResp 返回使用道具后的剩余数量与最新可用改名次数。
	CmdUseItemResp uint32 = 320
	// CmdAnalyzeCancelReq 取消当前进行中的复盘局面 AI 分析任务。
	CmdAnalyzeCancelReq uint32 = 321
	// CmdRoomReadyReq 切换 PVP 房间准备状态（赛前准备或终局再来一局）。
	CmdRoomReadyReq uint32 = 322
	// CmdRoomConfigReq 房主在非对局阶段修改房间局时/步时配置。
	CmdRoomConfigReq uint32 = 323
	// CmdRoomLobbyNotify 推送 PVP 房间准备态、局时/步时配置与阶段变化。
	CmdRoomLobbyNotify uint32 = 324
	// CmdPeerPresenceNotify 实时推送同房间对手的在线/掉线状态变更。
	CmdPeerPresenceNotify uint32 = 325
	// CmdDrawOfferNotify PVP 模式下向对手推送和棋请求或取消通知。
	CmdDrawOfferNotify uint32 = 326
	// CmdDrawReplyReq PVP 模式下对手回应和棋请求（同意/拒绝）。
	CmdDrawReplyReq uint32 = 327
	// CmdUndoOfferNotify PVP 模式下向对手推送悔棋请求或取消通知。
	CmdUndoOfferNotify uint32 = 328
	// CmdUndoReplyReq PVP 模式下对手回应悔棋请求（同意/拒绝）。
	CmdUndoReplyReq uint32 = 329
	// CmdUndoResp PVP 模式下返回悔棋请求状态与对手回应结果。
	CmdUndoResp uint32 = 330

	// CmdShopListReq 请求积分商城皮肤列表与当前积分余额。
	CmdShopListReq uint32 = 401
	// CmdShopListResp 返回积分余额与皮肤商城列表。
	CmdShopListResp uint32 = 402
	// CmdShopBuyReq 请求幂等兑换指定皮肤。
	CmdShopBuyReq uint32 = 403
	// CmdShopBuyResp 返回兑换成功订单号与剩余积分。
	CmdShopBuyResp uint32 = 404
	// CmdSkinEquipReq 请求装备指定已拥有皮肤。
	CmdSkinEquipReq uint32 = 405
	// CmdSkinEquipResp 返回装备后的皮肤品类与最新装扮快照。
	CmdSkinEquipResp uint32 = 406
)

// 匹配模式枚举（与 proto/client/lobby.proto MatchType 对齐）。
const (
	// MatchTypeRankedPvP 表示在线 ELO 排位匹配。
	MatchTypeRankedPvP int32 = 1
	// MatchTypePvEAI 表示直接与 C++ 揭棋 AI 开局。
	MatchTypePvEAI int32 = 2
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
	// ErrRateLimited 表示请求过于频繁，已被限流。
	ErrRateLimited int32 = 1004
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

	// ErrInsufficientPoints 表示积分余额不足。
	ErrInsufficientPoints int32 = 3001
	// ErrSkinNotFound 表示目标皮肤不存在或已下架。
	ErrSkinNotFound int32 = 3002
	// ErrSkinAlreadyOwned 表示用户已拥有该皮肤，无需重复购买。
	ErrSkinAlreadyOwned int32 = 3003
	// ErrDuplicateOrder 表示幂等订单号冲突。
	ErrDuplicateOrder int32 = 3004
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

// LoginReq 表示登录、游客登录、游客就地升级或 JWT 令牌恢复请求。
type LoginReq struct {
	Token        string `json:"token,omitempty"`
	UID          int64  `json:"uid,omitempty"`
	Nickname     string `json:"nickname,omitempty"`
	IsGuest      bool   `json:"is_guest,omitempty"`
	UpgradeGuest bool   `json:"upgrade_guest,omitempty"`
}

// LoginResp 表示登录成功响应，返回身份、用户名、游客标识、JWT 令牌、ELO 战绩、分难度人机战绩、积分、皮肤装扮与活跃房间号。
type LoginResp struct {
	UID              int64                  `json:"uid"`
	Username         string                 `json:"username,omitempty"`
	Nickname         string                 `json:"nickname"`
	IsGuest          bool                   `json:"is_guest"`
	AvatarID         string                 `json:"avatar_id,omitempty"`
	RemainingRenames int                    `json:"remaining_renames"`
	Token            string                 `json:"token"`
	ELO              int32                  `json:"elo"`
	RankTitle        string                 `json:"rank_title"`
	Wins             int32                  `json:"wins"`
	Losses           int32                  `json:"losses"`
	Draws            int32                  `json:"draws"`
	PvEStats         lobby.PvEStats         `json:"pve_stats"`
	PvPStats         lobby.DifficultyRecord `json:"pvp_stats"`
	Points           int64                  `json:"points"`
	Skins            rpc.SkinLoadout        `json:"skins"`
	RoomID           string                 `json:"room_id,omitempty"`
}

// UpdateProfileReq 表示修改昵称和/或预设头像请求。
type UpdateProfileReq struct {
	Nickname string `json:"nickname,omitempty"`
	AvatarID string `json:"avatar_id,omitempty"`
}

// UpdateProfileResp 表示资料更新成功响应（若触发礼品码兑换则附带最新积分）。
type UpdateProfileResp struct {
	UID              int64  `json:"uid"`
	Nickname         string `json:"nickname"`
	AvatarID         string `json:"avatar_id,omitempty"`
	RemainingRenames int    `json:"remaining_renames"`
	GiftRedeemed     bool   `json:"gift_redeemed,omitempty"`
	GiftDelta        int64  `json:"gift_delta,omitempty"`
	Points           int64  `json:"points,omitempty"`
}

// HeartbeatResp 表示心跳响应载荷。
type HeartbeatResp struct {
	ServerTimeMs int64 `json:"server_time_ms"`
}

// KickOutNotify 表示顶号踢人通知载荷。
type KickOutNotify struct {
	Reason string `json:"reason"`
}

// MatchStartReq 表示发起在线匹配或人机直接开局请求。
type MatchStartReq struct {
	Mode          rpc.GameMode     `json:"mode,omitempty"`
	MatchType     int32            `json:"match_type,omitempty"`
	AIDifficulty  rpc.AIDifficulty `json:"ai_difficulty,omitempty"`
	PreferredSide rpc.Side         `json:"preferred_side,omitempty"`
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

// ChatHistoryNotify 表示向客户端同步房间近期聊天历史记录的推送载荷。
type ChatHistoryNotify struct {
	RoomID   string              `json:"room_id"`
	Messages []lobby.ChatMessage `json:"messages"`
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
	RoomID         string       `json:"room_id,omitempty"`
	Mode           rpc.GameMode `json:"mode,omitempty"`
	StepTimeoutMs  int64        `json:"step_timeout_ms,omitempty"`
	TotalTimeoutMs int64        `json:"total_timeout_ms,omitempty"`
	RequireReady   bool         `json:"require_ready,omitempty"`
}

// RoomReadyReq 表示 PVP 房间内玩家切换准备状态请求（赛前准备或终局再来一局）。
type RoomReadyReq struct {
	RoomID string `json:"room_id,omitempty"`
	Ready  bool   `json:"ready"`
}

// RoomConfigReq 表示房主在非对局阶段调整房间局时与步时请求。
type RoomConfigReq struct {
	RoomID         string `json:"room_id,omitempty"`
	TotalTimeoutMs int64  `json:"total_timeout_ms"`
	StepTimeoutMs  int64  `json:"step_timeout_ms"`
}

// RoomLobbyNotify 表示 PVP 房间赛前/赛后准备态与时间配置的同步推送。
type RoomLobbyNotify struct {
	RoomID         string `json:"room_id"`
	HostUID        int64  `json:"host_uid"`
	RedUID         int64  `json:"red_uid"`
	RedNickname    string `json:"red_nickname,omitempty"`
	RedAvatar      string `json:"red_avatar,omitempty"`
	RedReady       bool   `json:"red_ready"`
	BlackUID       int64  `json:"black_uid"`
	BlackNickname  string `json:"black_nickname,omitempty"`
	BlackAvatar    string `json:"black_avatar,omitempty"`
	BlackReady     bool   `json:"black_ready"`
	TotalTimeoutMs int64  `json:"total_timeout_ms"`
	StepTimeoutMs  int64  `json:"step_timeout_ms"`
	Phase          string `json:"phase"`
	RoundNum       int32  `json:"round_num"`
	ConfigChanged  bool   `json:"config_changed,omitempty"`
	Notice         string `json:"notice,omitempty"`
}

// PeerPresenceNotify 表示同房间对手在线/离线状态实时推送。
type PeerPresenceNotify struct {
	RoomID string `json:"room_id"`
	UID    int64  `json:"uid"`
	Online bool   `json:"online"`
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
	RoomID            string            `json:"room_id"`
	ActorUID          int64             `json:"actor_uid"`
	Move              rpc.Move          `json:"move"`
	Revealed          bool              `json:"revealed"`
	RevealedPiece     rpc.PieceType     `json:"revealed_piece"`
	Captured          bool              `json:"captured"`
	CapturedPiece     rpc.PieceType     `json:"captured_piece"`
	CapturedWasHidden bool              `json:"captured_was_hidden"`
	IsCheck           bool              `json:"is_check"`
	Snapshot          *rpc.RoomSnapshot `json:"snapshot"`
}

// ResignReq 表示认输请求。
type ResignReq struct {
	RoomID string `json:"room_id"`
}

// UndoReq 表示人机悔棋请求。
type UndoReq struct {
	RoomID string `json:"room_id"`
}

// HintReq 表示请求 AI 走法提示。
type HintReq struct {
	RoomID string `json:"room_id,omitempty"`
}

// HintResp 表示 AI 推荐走法响应。
type HintResp struct {
	RoomID          string       `json:"room_id"`
	MoveCount       int32        `json:"move_count"`
	From            rpc.Position `json:"from"`
	To              rpc.Position `json:"to"`
	WinrateEstimate float64      `json:"winrate_estimate"`
}

// DrawOfferReq 表示玩家在人机对局中发起和棋请求。
type DrawOfferReq struct {
	RoomID string `json:"room_id,omitempty"`
}

// DrawOfferResp 表示和棋请求状态或评估/回应结果。
type DrawOfferResp struct {
	RoomID         string `json:"room_id"`
	Accepted       bool   `json:"accepted"`
	Pending        bool   `json:"pending,omitempty"`
	Message        string `json:"message,omitempty"`
	RemainingCount *int32 `json:"remaining_count,omitempty"`
}

// DrawOfferNotify 表示 PVP 模式下向对手推送的和棋请求通知（active=false 表示取消/关闭弹窗）。
type DrawOfferNotify struct {
	RoomID       string `json:"room_id"`
	FromUID      int64  `json:"from_uid,omitempty"`
	FromNickname string `json:"from_nickname,omitempty"`
	Active       bool   `json:"active"`
}

// DrawReplyReq 表示 PVP 模式下对手回应和棋请求。
type DrawReplyReq struct {
	RoomID string `json:"room_id,omitempty"`
	Accept bool   `json:"accept"`
}

// UndoOfferNotify 表示 PVP 模式下向对手推送的悔棋请求通知（active=false 表示取消/关闭弹窗）。
type UndoOfferNotify struct {
	RoomID       string `json:"room_id"`
	FromUID      int64  `json:"from_uid,omitempty"`
	FromNickname string `json:"from_nickname,omitempty"`
	Steps        int32  `json:"steps,omitempty"`
	Active       bool   `json:"active"`
	TimeoutSec   int32  `json:"timeout_sec,omitempty"`
	ExpiresAtMs  int64  `json:"expires_at_ms,omitempty"`
}

// UndoReplyReq 表示 PVP 模式下对手回应悔棋请求。
type UndoReplyReq struct {
	RoomID string `json:"room_id,omitempty"`
	Accept bool   `json:"accept"`
}

// UndoResp 表示 PVP 模式下悔棋请求的状态或对手回应结果。
type UndoResp struct {
	RoomID         string `json:"room_id"`
	Accepted       bool   `json:"accepted"`
	Pending        bool   `json:"pending,omitempty"`
	Message        string `json:"message,omitempty"`
	TimeoutSec     int32  `json:"timeout_sec,omitempty"`
	ExpiresAtMs    int64  `json:"expires_at_ms,omitempty"`
	RemainingCount *int32 `json:"remaining_count,omitempty"`
}

// AnalyzeReq 表示复盘只读局面 AI 分析请求。
type AnalyzeReq struct {
	RequestID   string             `json:"request_id,omitempty"`
	Mode        rpc.GameMode       `json:"mode,omitempty"`
	CurrentTurn rpc.Side           `json:"current_turn"`
	Pieces      []rpc.VisiblePiece `json:"pieces"`
}

// AnalyzeResp 表示复盘只读局面 AI 分析响应。
type AnalyzeResp struct {
	RequestID       string       `json:"request_id,omitempty"`
	From            rpc.Position `json:"from"`
	To              rpc.Position `json:"to"`
	WinrateEstimate float64      `json:"winrate_estimate"`
}

// AnalyzeCancelReq 表示取消进行中的复盘 AI 分析请求。
type AnalyzeCancelReq struct {
	RequestID string `json:"request_id,omitempty"`
}

// LeaveRoomReq 表示主动退出房间请求。
type LeaveRoomReq struct {
	RoomID string `json:"room_id,omitempty"`
}

// LeaveRoomResp 表示主动退出房间响应。
type LeaveRoomResp struct {
	RoomID string `json:"room_id,omitempty"`
	Left   bool   `json:"left"`
}

// GameOverNotify 表示终局推送载荷，包含胜负原因、双方 ELO 增减量、人机分难度战绩与幂等积分奖励。
type GameOverNotify struct {
	RoomID            string                  `json:"room_id"`
	MatchID           string                  `json:"match_id"`
	RedUID            int64                   `json:"red_uid"`
	BlackUID          int64                   `json:"black_uid"`
	Winner            rpc.Side                `json:"winner"`
	Reason            rpc.GameOverReason      `json:"reason"`
	RedELODelta       int32                   `json:"red_elo_delta"`
	BlackELODelta     int32                   `json:"black_elo_delta"`
	RedELO            int32                   `json:"red_elo,omitempty"`
	BlackELO          int32                   `json:"black_elo,omitempty"`
	RedPointsReward   int64                   `json:"red_points_reward,omitempty"`
	BlackPointsReward int64                   `json:"black_points_reward,omitempty"`
	RedPoints         int64                   `json:"red_points,omitempty"`
	BlackPoints       int64                   `json:"black_points,omitempty"`
	RedPvEStats       *lobby.PvEStats         `json:"red_pve_stats,omitempty"`
	BlackPvEStats     *lobby.PvEStats         `json:"black_pve_stats,omitempty"`
	RedPvPStats       *lobby.DifficultyRecord `json:"red_pvp_stats,omitempty"`
	BlackPvPStats     *lobby.DifficultyRecord `json:"black_pvp_stats,omitempty"`
	UndoPenalty       bool                    `json:"undo_penalty,omitempty"`
}

// ShopListReq 表示积分商城列表查询请求。
type ShopListReq struct {
	Category shop.SkinCategory `json:"category,omitempty"`
}

// ShopListResp 表示积分商城查询响应。
type ShopListResp struct {
	CurrentPoints int64           `json:"current_points"`
	Items         []shop.SkinItem `json:"items"`
}

// ShopBuyReq 表示皮肤幂等兑换请求。
type ShopBuyReq struct {
	SkinID        int64  `json:"skin_id"`
	ClientOrderNo string `json:"client_order_no"`
}

// ShopBuyResp 表示皮肤兑换结果响应。
type ShopBuyResp struct {
	OrderNo         string `json:"order_no"`
	RemainingPoints int64  `json:"remaining_points"`
	SkinID          int64  `json:"skin_id"`
	IdempotentHit   bool   `json:"idempotent_hit,omitempty"`
}

// SkinEquipReq 表示装备皮肤请求。
type SkinEquipReq struct {
	SkinID int64 `json:"skin_id"`
}

// SkinEquipResp 表示装备皮肤成功响应。
type SkinEquipResp struct {
	SkinID   int64             `json:"skin_id"`
	Category shop.SkinCategory `json:"category"`
	Skins    rpc.SkinLoadout   `json:"skins"`
}

// UseItemReq 表示使用背包消耗品道具请求。
type UseItemReq struct {
	ItemID int64 `json:"item_id"`
}

// UseItemResp 表示使用背包消耗品道具成功响应。
type UseItemResp struct {
	ItemID           int64 `json:"item_id"`
	RemainingCount   int   `json:"remaining_count"`
	RemainingRenames int   `json:"remaining_renames"`
}
