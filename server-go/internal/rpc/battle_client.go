package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// 棋类与对局领域枚举（与 C++ common/types.h & proto/common/types.proto 保持完全一致）
type GameMode int32

const (
	GameModeJieqi   GameMode = 1
	GameModeXiangqi GameMode = 2
	GameModeBanqi   GameMode = 3
)

type Side int32

const (
	SideNone  Side = 0
	SideRed   Side = 1
	SideBlack Side = 2
)

type PieceType int32

const (
	PieceNone     PieceType = 0
	PieceHidden   PieceType = 1 // 暗子脱敏值，客户端永不能获知未翻暗子真实身份
	PieceGeneral  PieceType = 2
	PieceAdvisor  PieceType = 3
	PieceElephant PieceType = 4
	PieceHorse    PieceType = 5
	PieceChariot  PieceType = 6
	PieceCannon   PieceType = 7
	PieceSoldier  PieceType = 8
)

type RoomState int32

const (
	RoomStateWaiting  RoomState = 0
	RoomStatePlaying  RoomState = 1
	RoomStateFinished RoomState = 2
)

type GameOverReason int32

const (
	GameOverNone              GameOverReason = 0
	GameOverCheckmate         GameOverReason = 1
	GameOverResign            GameOverReason = 2
	GameOverStepTimeout       GameOverReason = 3
	GameOverTotalTimeout      GameOverReason = 4
	GameOverDisconnectTimeout GameOverReason = 5
	GameOverDrawAgreed        GameOverReason = 6
	GameOverStalemate         GameOverReason = 7
)

type Position struct {
	Row int32 `json:"row"`
	Col int32 `json:"col"`
}

type Move struct {
	From Position `json:"from"`
	To   Position `json:"to"`
}

// VisiblePiece 是 C++ 权威引擎输出的脱敏棋子视图（is_hidden==true 时 Type 恒为 PieceHidden）。
type VisiblePiece struct {
	PieceID  int32     `json:"piece_id"`
	Side     Side      `json:"side"`
	Type     PieceType `json:"type"`
	IsHidden bool      `json:"is_hidden"`
	Row      int32     `json:"row"`
	Col      int32     `json:"col"`
}

// SkinLoadout carries a player's equipped cosmetic skin IDs for snapshot sync.
type SkinLoadout struct {
	BoardSkinID   int64 `json:"board_skin_id"`
	PieceSkinID   int64 `json:"piece_skin_id"`
	AvatarFrameID int64 `json:"avatar_frame_id,omitempty"`
}

// PlayerView represents a seated player's identity, clock, and equipped skins.
type PlayerView struct {
	UID         int64        `json:"uid"`
	Nickname    string       `json:"nickname"`
	AvatarID    string       `json:"avatar_id,omitempty"`
	Online      bool         `json:"online"`
	TotalLeftMs int64        `json:"total_left_ms"`
	StepLeftMs  int64        `json:"step_left_ms"`
	Skins       *SkinLoadout `json:"skins,omitempty"`
}

type RoomSnapshot struct {
	RoomID              string         `json:"room_id"`
	MatchID             string         `json:"match_id"`
	State               RoomState      `json:"state"`
	Mode                GameMode       `json:"mode"`
	SeqVersion          uint32         `json:"seq_version"`
	CurrentTurn         Side           `json:"current_turn"`
	MoveCount           int32          `json:"move_count"`
	Winner              Side           `json:"winner"`
	GameOverReason      GameOverReason `json:"game_over_reason"`
	RedPlayer           PlayerView     `json:"red_player"`
	BlackPlayer         PlayerView     `json:"black_player"`
	Pieces              []VisiblePiece `json:"pieces"`
	RedCaptured         []PieceType    `json:"red_captured"`
	RedCapturedHidden   []bool         `json:"red_captured_hidden"`
	BlackCaptured       []PieceType    `json:"black_captured"`
	BlackCapturedHidden []bool         `json:"black_captured_hidden"`
}

type MoveOutcome struct {
	Revealed          bool           `json:"revealed"`
	RevealedPiece     PieceType      `json:"revealed_piece"`
	Captured          bool           `json:"captured"`
	CapturedPiece     PieceType      `json:"captured_piece"`
	CapturedWasHidden bool           `json:"captured_was_hidden"`
	IsCheck           bool           `json:"is_check"`
	GameOver          bool           `json:"game_over"`
	Winner            Side           `json:"winner"`
	Reason            GameOverReason `json:"reason"`
	Snapshot          *RoomSnapshot  `json:"snapshot"`
}

type GameOverInfo struct {
	RoomID   string         `json:"room_id"`
	MatchID  string         `json:"match_id"`
	RedUID   int64          `json:"red_uid"`
	BlackUID int64          `json:"black_uid"`
	Winner   Side           `json:"winner"`
	Reason   GameOverReason `json:"reason"`
}

type RoomEvent struct {
	Event    string         `json:"event"`
	RoomID   string         `json:"room_id"`
	MatchID  string         `json:"match_id"`
	RedUID   int64          `json:"red_uid"`
	BlackUID int64          `json:"black_uid"`
	Winner   Side           `json:"winner"`
	Reason   GameOverReason `json:"reason"`
}

type CreateRoomParams struct {
	RoomID              string
	MatchID             string
	Mode                GameMode
	RedUID              int64
	RedNickname         string
	BlackUID            int64 // 0 表示等待第二名玩家通过 JoinRoom 加入
	BlackNickname       string
	StepTimeoutMs       int64
	TotalTimeoutMs      int64
	DisconnectTimeoutMs int64
	UnlimitedTime       bool
}

// BattleBackend 抽象 Go Gateway 调用 C++ 权威战斗引擎的后端通道：
// - 生产 Linux 环境由 GRPCBattleClient 实现（对接 C++ battle_server gRPC）；
// - 本地 / Windows 环境由 SubprocessBattleClient 实现（直连 C++ battle_bridge 进程）；
// 两者均确保 100% 规则权威与暗子洗牌严格留在 C++ 侧。
type BattleBackend interface {
	Target() string
	HealthCheck(ctx context.Context) error
	CreateRoom(ctx context.Context, params CreateRoomParams) (*RoomSnapshot, error)
	JoinRoom(ctx context.Context, roomID string, uid int64, nickname string) (*RoomSnapshot, error)
	GetSnapshot(ctx context.Context, roomID string, viewerUID int64) (*RoomSnapshot, error)
	SubmitMove(ctx context.Context, roomID string, uid int64, move Move) (*MoveOutcome, error)
	UndoMove(ctx context.Context, roomID string, uid int64, steps int32) (*RoomSnapshot, error)
	Resign(ctx context.Context, roomID string, uid int64) (*GameOverInfo, error)
	UpdatePresence(ctx context.Context, roomID string, uid int64, online bool) error
	RemoveRoom(ctx context.Context, roomID string) error
	Events() <-chan RoomEvent
	Close() error
}

// DefaultBridgeBinary 尝试按常见相对路径定位 C++ battle_bridge 可执行文件。
func DefaultBridgeBinary() string {
	if v := os.Getenv("BATTLE_BRIDGE_BIN"); v != "" {
		return v
	}
	name := "battle_bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidates := []string{
		filepath.Join("..", "server-cpp", "build", name),
		filepath.Join("..", "..", "..", "server-cpp", "build", name),
		filepath.Join("server-cpp", "build", name),
		filepath.Join(".", name),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return name
}

// ---------------------------------------------------------------------------
// SubprocessBattleClient: 拉起 C++ battle_bridge 子进程并通过 JSON-Line 通信
// ---------------------------------------------------------------------------

// ErrBridgeClosed is returned when the battle_bridge subprocess exits unexpectedly.
var ErrBridgeClosed = errors.New("battle bridge subprocess closed")

// ErrGameAlreadyOver indicates the battle room has already reached a terminal state.
var ErrGameAlreadyOver = errors.New("game already over")

// GameAlreadyOverError wraps ErrGameAlreadyOver with the room's terminal
// GameOverInfo so callers can reconcile settlement idempotently.
type GameAlreadyOverError struct {
	Info GameOverInfo
}

// Error implements the error interface.
func (e *GameAlreadyOverError) Error() string {
	return ErrGameAlreadyOver.Error()
}

// Unwrap allows errors.Is(err, ErrGameAlreadyOver) checks.
func (e *GameAlreadyOverError) Unwrap() error {
	return ErrGameAlreadyOver
}

const bridgeEventSendTimeout = 2 * time.Second

type bridgeRawLine struct {
	Type              string         `json:"type"`
	ReqID             int64          `json:"req_id"`
	OK                bool           `json:"ok"`
	Error             string         `json:"error"`
	Pong              bool           `json:"pong"`
	Event             string         `json:"event"`
	RoomID            string         `json:"room_id"`
	MatchID           string         `json:"match_id"`
	RedUID            int64          `json:"red_uid"`
	BlackUID          int64          `json:"black_uid"`
	Revealed          bool           `json:"revealed"`
	RevealedPiece     PieceType      `json:"revealed_piece"`
	Captured          bool           `json:"captured"`
	CapturedPiece     PieceType      `json:"captured_piece"`
	CapturedWasHidden bool           `json:"captured_was_hidden"`
	IsCheck           bool           `json:"is_check"`
	GameOver          bool           `json:"game_over"`
	Winner            Side           `json:"winner"`
	Reason            GameOverReason `json:"reason"`
	Snapshot          *RoomSnapshot  `json:"snapshot"`
}

type SubprocessBattleClient struct {
	binPath string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser

	writeMu sync.Mutex
	nextReq atomic.Int64

	pendingMu sync.Mutex
	closed    bool
	pending   map[int64]chan bridgeRawLine

	eventsCh  chan RoomEvent
	readDone  chan struct{}
	closeOnce sync.Once
}

func NewSubprocessBattleClient(binPath string) (*SubprocessBattleClient, error) {
	if binPath == "" {
		binPath = DefaultBridgeBinary()
	}
	cmd := exec.Command(binPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("bridge stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("bridge stdout pipe: %w", err)
	}
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start battle_bridge (%s): %w", binPath, err)
	}

	c := &SubprocessBattleClient{
		binPath:  binPath,
		cmd:      cmd,
		stdin:    stdin,
		stdout:   stdout,
		pending:  make(map[int64]chan bridgeRawLine),
		eventsCh: make(chan RoomEvent, 64),
		readDone: make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *SubprocessBattleClient) Target() string {
	return "bridge://" + c.binPath
}

func (c *SubprocessBattleClient) Events() <-chan RoomEvent {
	return c.eventsCh
}

func (c *SubprocessBattleClient) readLoop() {
	defer func() {
		c.pendingMu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()
		close(c.eventsCh)
		close(c.readDone)
	}()

	scanner := bufio.NewScanner(c.stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg bridgeRawLine
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "resp":
			c.pendingMu.Lock()
			ch, ok := c.pending[msg.ReqID]
			if ok {
				delete(c.pending, msg.ReqID)
			}
			c.pendingMu.Unlock()
			if ok {
				ch <- msg
			}
		case "event":
			ev := RoomEvent{
				Event:    msg.Event,
				RoomID:   msg.RoomID,
				MatchID:  msg.MatchID,
				RedUID:   msg.RedUID,
				BlackUID: msg.BlackUID,
				Winner:   msg.Winner,
				Reason:   msg.Reason,
			}
			select {
			case c.eventsCh <- ev:
			default:
				timer := time.NewTimer(bridgeEventSendTimeout)
				select {
				case c.eventsCh <- ev:
					if !timer.Stop() {
						<-timer.C
					}
				case <-timer.C:
				}
			}
		}
	}
}

func (c *SubprocessBattleClient) call(ctx context.Context, payload map[string]any) (bridgeRawLine, error) {
	reqID := c.nextReq.Add(1)
	payload["req_id"] = reqID

	raw, err := json.Marshal(payload)
	if err != nil {
		return bridgeRawLine{}, err
	}
	raw = append(raw, '\n')

	respCh := make(chan bridgeRawLine, 1)
	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return bridgeRawLine{}, ErrBridgeClosed
	}
	c.pending[reqID] = respCh
	c.pendingMu.Unlock()

	c.writeMu.Lock()
	_, writeErr := c.stdin.Write(raw)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.pendingMu.Lock()
		delete(c.pending, reqID)
		c.pendingMu.Unlock()
		return bridgeRawLine{}, fmt.Errorf("write bridge stdin: %w", writeErr)
	}

	select {
	case resp, ok := <-respCh:
		if !ok {
			return bridgeRawLine{}, ErrBridgeClosed
		}
		if !resp.OK {
			if resp.Error == "" {
				return resp, errors.New("battle bridge request failed")
			}
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, reqID)
		c.pendingMu.Unlock()
		return bridgeRawLine{}, ctx.Err()
	}
}

func (c *SubprocessBattleClient) HealthCheck(ctx context.Context) error {
	_, err := c.call(ctx, map[string]any{"op": "ping"})
	return err
}

func (c *SubprocessBattleClient) CreateRoom(ctx context.Context, p CreateRoomParams) (*RoomSnapshot, error) {
	mode := p.Mode
	if mode == 0 {
		mode = GameModeJieqi
	}
	req := map[string]any{
		"op":             "create_room",
		"room_id":        p.RoomID,
		"match_id":       p.MatchID,
		"mode":           int32(mode),
		"red_uid":        p.RedUID,
		"red_nickname":   p.RedNickname,
		"black_uid":      p.BlackUID,
		"black_nickname": p.BlackNickname,
	}
	if p.UnlimitedTime {
		req["unlimited_time"] = true
	} else {
		if p.StepTimeoutMs > 0 {
			req["step_timeout_ms"] = p.StepTimeoutMs
		}
		if p.TotalTimeoutMs > 0 {
			req["total_timeout_ms"] = p.TotalTimeoutMs
		}
	}
	if p.DisconnectTimeoutMs > 0 {
		req["disconnect_timeout_ms"] = p.DisconnectTimeoutMs
	}
	resp, err := c.call(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Snapshot, nil
}

func (c *SubprocessBattleClient) JoinRoom(ctx context.Context, roomID string, uid int64, nickname string) (*RoomSnapshot, error) {
	resp, err := c.call(ctx, map[string]any{
		"op":       "join_room",
		"room_id":  roomID,
		"uid":      uid,
		"nickname": nickname,
	})
	if err != nil {
		return nil, err
	}
	return resp.Snapshot, nil
}

func (c *SubprocessBattleClient) GetSnapshot(ctx context.Context, roomID string, viewerUID int64) (*RoomSnapshot, error) {
	resp, err := c.call(ctx, map[string]any{
		"op":         "get_snapshot",
		"room_id":    roomID,
		"viewer_uid": viewerUID,
	})
	if err != nil {
		return nil, err
	}
	return resp.Snapshot, nil
}

func (c *SubprocessBattleClient) SubmitMove(ctx context.Context, roomID string, uid int64, move Move) (*MoveOutcome, error) {
	resp, err := c.call(ctx, map[string]any{
		"op":       "submit_move",
		"room_id":  roomID,
		"uid":      uid,
		"from_row": move.From.Row,
		"from_col": move.From.Col,
		"to_row":   move.To.Row,
		"to_col":   move.To.Col,
	})
	if err != nil {
		return nil, wrapBridgeGameOverErr(resp, err)
	}
	return &MoveOutcome{
		Revealed:          resp.Revealed,
		RevealedPiece:     resp.RevealedPiece,
		Captured:          resp.Captured,
		CapturedPiece:     resp.CapturedPiece,
		CapturedWasHidden: resp.CapturedWasHidden,
		IsCheck:           resp.IsCheck,
		GameOver:          resp.GameOver,
		Winner:            resp.Winner,
		Reason:            resp.Reason,
		Snapshot:          resp.Snapshot,
	}, nil
}

// UndoMove reverts the latest steps half-moves in roomID via battle_bridge.
func (c *SubprocessBattleClient) UndoMove(ctx context.Context, roomID string, uid int64, steps int32) (*RoomSnapshot, error) {
	resp, err := c.call(ctx, map[string]any{
		"op":      "undo_move",
		"room_id": roomID,
		"uid":     uid,
		"steps":   steps,
	})
	if err != nil {
		return nil, err
	}
	return resp.Snapshot, nil
}

func (c *SubprocessBattleClient) Resign(ctx context.Context, roomID string, uid int64) (*GameOverInfo, error) {
	resp, err := c.call(ctx, map[string]any{
		"op":      "resign",
		"room_id": roomID,
		"uid":     uid,
	})
	if err != nil {
		return nil, wrapBridgeGameOverErr(resp, err)
	}
	return &GameOverInfo{
		RoomID:   resp.RoomID,
		MatchID:  resp.MatchID,
		RedUID:   resp.RedUID,
		BlackUID: resp.BlackUID,
		Winner:   resp.Winner,
		Reason:   resp.Reason,
	}, nil
}

func wrapBridgeGameOverErr(resp bridgeRawLine, err error) error {
	if resp.GameOver || resp.Error == "game_already_over" || resp.Error == "game already over" {
		if resp.RoomID != "" || resp.Winner != SideNone || resp.Reason != GameOverNone {
			return &GameAlreadyOverError{
				Info: GameOverInfo{
					RoomID:   resp.RoomID,
					MatchID:  resp.MatchID,
					RedUID:   resp.RedUID,
					BlackUID: resp.BlackUID,
					Winner:   resp.Winner,
					Reason:   resp.Reason,
				},
			}
		}
		return ErrGameAlreadyOver
	}
	return err
}

func (c *SubprocessBattleClient) UpdatePresence(ctx context.Context, roomID string, uid int64, online bool) error {
	_, err := c.call(ctx, map[string]any{
		"op":      "update_presence",
		"room_id": roomID,
		"uid":     uid,
		"online":  online,
	})
	return err
}

func (c *SubprocessBattleClient) RemoveRoom(ctx context.Context, roomID string) error {
	_, err := c.call(ctx, map[string]any{
		"op":      "remove_room",
		"room_id": roomID,
	})
	return err
}

func (c *SubprocessBattleClient) Close() error {
	var waitErr error
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		_ = c.stdin.Close()
		c.writeMu.Unlock()

		select {
		case <-c.readDone:
		case <-time.After(2 * time.Second):
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			<-c.readDone
		}
		waitErr = c.cmd.Wait()
	})
	return waitErr
}
