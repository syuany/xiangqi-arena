package gateway

import (
	"encoding/json"
	"time"

	"xiangqi-arena/internal/rpc"
)

// WebSocket 业务指令集（与 proto/client/envelope.proto 对齐）
const (
	CmdLoginReq           uint32 = 101
	CmdLoginResp          uint32 = 102
	CmdHeartbeatReq       uint32 = 103
	CmdHeartbeatResp      uint32 = 104
	CmdKickOutNotify      uint32 = 105
	CmdRoomCreateReq      uint32 = 300
	CmdRoomJoinReq        uint32 = 301
	CmdRoomSnapshotNotify uint32 = 302
	CmdMoveReq            uint32 = 303
	CmdMoveBroadcast      uint32 = 304
	CmdResignReq          uint32 = 305
	CmdGameOverNotify     uint32 = 308
	CmdRoomSnapshotReq    uint32 = 309
)

// 统一错误码（与 proto/common/types.proto 对齐）
const (
	ErrOK             int32 = 0
	ErrInternal       int32 = 1000
	ErrInvalidParam   int32 = 1001
	ErrUnauthorized   int32 = 1002
	ErrDuplicateLogin int32 = 1003
	ErrRoomNotFound   int32 = 2003
	ErrIllegalMove    int32 = 2005
)

type Envelope struct {
	Cmd         uint32          `json:"cmd"`
	Seq         uint64          `json:"seq,omitempty"`
	TimestampMs int64           `json:"timestamp_ms"`
	Code        int32           `json:"code"`
	Message     string          `json:"message,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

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

type LoginReq struct {
	UID      int64  `json:"uid,omitempty"`
	Nickname string `json:"nickname"`
}

type LoginResp struct {
	UID      int64  `json:"uid"`
	Nickname string `json:"nickname"`
	RoomID   string `json:"room_id,omitempty"`
}

type HeartbeatResp struct {
	ServerTimeMs int64 `json:"server_time_ms"`
}

type KickOutNotify struct {
	Reason string `json:"reason"`
}

type RoomCreateReq struct {
	RoomID        string       `json:"room_id,omitempty"`
	Mode          rpc.GameMode `json:"mode,omitempty"`
	StepTimeoutMs int64        `json:"step_timeout_ms,omitempty"`
}

type RoomJoinReq struct {
	RoomID string `json:"room_id"`
}

type RoomSnapshotReq struct {
	RoomID string `json:"room_id"`
}

type MoveReq struct {
	RoomID string       `json:"room_id"`
	From   rpc.Position `json:"from"`
	To     rpc.Position `json:"to"`
}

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

type ResignReq struct {
	RoomID string `json:"room_id"`
}
