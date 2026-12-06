//go:build grpcproto

package rpc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	clientpb "xiangqi-arena/gen/client"
	commonpb "xiangqi-arena/gen/common"
	internalpb "xiangqi-arena/gen/internalpb"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// GRPCBattleClient 封装 Go Gateway / Match 调用 C++ BattleService 的生产级 gRPC 客户端。
// 需先在 Linux 执行 `make proto` 生成 `server-go/gen/` 并以 `-tags grpcproto` 编译启用。
type GRPCBattleClient struct {
	target     string
	conn       *grpc.ClientConn
	client     internalpb.BattleServiceClient
	eventsCh   chan RoomEvent
	streamCtx  context.Context
	cancelFunc context.CancelFunc
	wg         sync.WaitGroup
	closeOnce  sync.Once
}

func NewBattleClient(target string) *GRPCBattleClient {
	c, err := DialGRPCBattleClient(target)
	if err != nil {
		return &GRPCBattleClient{target: target, eventsCh: make(chan RoomEvent)}
	}
	return c
}

func NewGRPCBattleClient(target string) *GRPCBattleClient {
	return NewBattleClient(target)
}

func DialGRPCBattleClient(target string) (*GRPCBattleClient, error) {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial battle grpc (%s): %w", target, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &GRPCBattleClient{
		target:     target,
		conn:       conn,
		client:     internalpb.NewBattleServiceClient(conn),
		eventsCh:   make(chan RoomEvent, 64),
		streamCtx:  ctx,
		cancelFunc: cancel,
	}
	c.wg.Add(1)
	go c.streamEventsLoop()
	return c, nil
}

func (c *GRPCBattleClient) Target() string {
	return c.target
}

func (c *GRPCBattleClient) Events() <-chan RoomEvent {
	return c.eventsCh
}

const (
	grpcStreamReconnectInitBackoff = 200 * time.Millisecond
	grpcStreamReconnectMaxBackoff  = 5 * time.Second
)

func (c *GRPCBattleClient) streamEventsLoop() {
	defer c.wg.Done()
	defer close(c.eventsCh)

	if c.client == nil {
		return
	}

	backoff := grpcStreamReconnectInitBackoff
	for {
		if c.streamCtx.Err() != nil {
			return
		}
		stream, err := c.client.StreamRoomEvents(c.streamCtx, &internalpb.StreamRoomEventsReq{
			GatewayId: "gateway-1",
		})
		if err != nil {
			if !c.waitStreamBackoff(backoff) {
				return
			}
			backoff = nextStreamBackoff(backoff)
			continue
		}

		for {
			ev, recvErr := stream.Recv()
			if recvErr != nil {
				break
			}
			backoff = grpcStreamReconnectInitBackoff
			if goNotify := ev.GetGameOver(); goNotify != nil {
				var redUID, blackUID int64
				targets := ev.GetTargetUids()
				if len(targets) > 0 {
					redUID = targets[0]
				}
				if len(targets) > 1 {
					blackUID = targets[1]
				}
				out := RoomEvent{
					Event:    "game_over",
					RoomID:   goNotify.GetRoomId(),
					MatchID:  goNotify.GetMatchId(),
					RedUID:   redUID,
					BlackUID: blackUID,
					Winner:   Side(goNotify.GetWinner()),
					Reason:   GameOverReason(goNotify.GetReason()),
				}
				select {
				case c.eventsCh <- out:
				case <-c.streamCtx.Done():
					return
				}
			}
		}

		if !c.waitStreamBackoff(backoff) {
			return
		}
		backoff = nextStreamBackoff(backoff)
	}
}

func (c *GRPCBattleClient) waitStreamBackoff(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-c.streamCtx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextStreamBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > grpcStreamReconnectMaxBackoff {
		return grpcStreamReconnectMaxBackoff
	}
	return next
}

func (c *GRPCBattleClient) HealthCheck(ctx context.Context) error {
	if c.client == nil {
		return errors.New("grpc battle client not connected")
	}
	_, err := c.client.GetSnapshot(ctx, &internalpb.GetSnapshotReq{RoomId: "__healthcheck__"})
	return err
}

func (c *GRPCBattleClient) CreateRoom(ctx context.Context, p CreateRoomParams) (*RoomSnapshot, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	mode := p.Mode
	if mode == 0 {
		mode = GameModeJieqi
	}
	resp, err := c.client.CreateRoom(ctx, &internalpb.CreateRoomReq{
		RoomId:  p.RoomID,
		MatchId: p.MatchID,
		Mode:    commonpb.GameMode(mode),
		RedPlayer: &commonpb.PlayerInfo{
			Uid:      p.RedUID,
			Nickname: p.RedNickname,
		},
		BlackPlayer: &commonpb.PlayerInfo{
			Uid:      p.BlackUID,
			Nickname: p.BlackNickname,
		},
		StepTimeoutSec:  int32(p.StepTimeoutMs / 1000),
		TotalTimeoutSec: int32(p.TotalTimeoutMs / 1000),
		UnlimitedTime:   p.UnlimitedTime,
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		return nil, errors.New(resp.GetMessage())
	}
	return c.GetSnapshot(ctx, p.RoomID, p.RedUID)
}

func (c *GRPCBattleClient) JoinRoom(ctx context.Context, roomID string, uid int64, nickname string) (*RoomSnapshot, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	resp, err := c.client.JoinRoom(ctx, &internalpb.JoinRoomReq{
		RoomId: roomID,
		Player: &commonpb.PlayerInfo{
			Uid:      uid,
			Nickname: nickname,
		},
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		return nil, errors.New(resp.GetMessage())
	}
	return c.GetSnapshot(ctx, roomID, uid)
}

func (c *GRPCBattleClient) GetSnapshot(ctx context.Context, roomID string, viewerUID int64) (*RoomSnapshot, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	resp, err := c.client.GetSnapshot(ctx, &internalpb.GetSnapshotReq{
		RoomId:    roomID,
		ViewerUid: viewerUID,
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		return nil, fmt.Errorf("get snapshot failed: code=%v", resp.GetCode())
	}
	return fromProtoSnapshot(resp.GetSnapshot()), nil
}

func (c *GRPCBattleClient) SubmitMove(ctx context.Context, roomID string, uid int64, move Move) (*MoveOutcome, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	resp, err := c.client.SubmitMove(ctx, &internalpb.SubmitMoveReq{
		RoomId: roomID,
		Uid:    uid,
		Move: &commonpb.Move{
			From: &commonpb.Position{Row: move.From.Row, Col: move.From.Col},
			To:   &commonpb.Position{Row: move.To.Row, Col: move.To.Col},
		},
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		if resp.GetCode() == commonpb.ErrorCode_ERR_GAME_ALREADY_OVER {
			if goNotify := resp.GetGameOver(); goNotify != nil {
				return nil, &GameAlreadyOverError{
					Info: GameOverInfo{
						RoomID:  goNotify.GetRoomId(),
						MatchID: goNotify.GetMatchId(),
						Winner:  Side(goNotify.GetWinner()),
						Reason:  GameOverReason(goNotify.GetReason()),
					},
				}
			}
			return nil, ErrGameAlreadyOver
		}
		return nil, errors.New(resp.GetMessage())
	}
	snap, err := c.GetSnapshot(ctx, roomID, uid)
	if err != nil {
		return nil, err
	}
	bc := resp.GetBroadcast()
	out := &MoveOutcome{
		Revealed:          bc.GetRevealed(),
		RevealedPiece:     PieceType(bc.GetRevealedPiece()),
		Captured:          bc.GetCaptured(),
		CapturedPiece:     PieceType(bc.GetCapturedPiece()),
		CapturedWasHidden: bc.GetCapturedWasHidden(),
		IsCheck:           bc.GetIsCheck(),
		Snapshot:          snap,
	}
	if goNotify := resp.GetGameOver(); goNotify != nil {
		out.GameOver = true
		out.Winner = Side(goNotify.GetWinner())
		out.Reason = GameOverReason(goNotify.GetReason())
		if snap != nil {
			snap.State = RoomStateFinished
			snap.Winner = out.Winner
			snap.GameOverReason = out.Reason
		}
	}
	return out, nil
}

// UndoMove reverts the latest steps half-moves in roomID via BattleService gRPC.
func (c *GRPCBattleClient) UndoMove(ctx context.Context, roomID string, uid int64, steps int32) (*RoomSnapshot, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	resp, err := c.client.UndoMove(ctx, &internalpb.UndoMoveReq{
		RoomId: roomID,
		Uid:    uid,
		Steps:  steps,
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		return nil, errors.New(resp.GetMessage())
	}
	return fromProtoSnapshot(resp.GetSnapshot()), nil
}

func (c *GRPCBattleClient) Resign(ctx context.Context, roomID string, uid int64) (*GameOverInfo, error) {
	if c.client == nil {
		return nil, errors.New("grpc battle client not connected")
	}
	resp, err := c.client.Resign(ctx, &internalpb.InternalResignReq{
		RoomId: roomID,
		Uid:    uid,
	})
	if err != nil {
		return nil, err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		if resp.GetCode() == commonpb.ErrorCode_ERR_GAME_ALREADY_OVER {
			if goNotify := resp.GetGameOver(); goNotify != nil {
				return nil, &GameAlreadyOverError{
					Info: GameOverInfo{
						RoomID:  goNotify.GetRoomId(),
						MatchID: goNotify.GetMatchId(),
						Winner:  Side(goNotify.GetWinner()),
						Reason:  GameOverReason(goNotify.GetReason()),
					},
				}
			}
			return nil, ErrGameAlreadyOver
		}
		return nil, fmt.Errorf("resign failed: code=%v", resp.GetCode())
	}
	goNotify := resp.GetGameOver()
	return &GameOverInfo{
		RoomID:  goNotify.GetRoomId(),
		MatchID: goNotify.GetMatchId(),
		Winner:  Side(goNotify.GetWinner()),
		Reason:  GameOverReason(goNotify.GetReason()),
	}, nil
}

func (c *GRPCBattleClient) UpdatePresence(ctx context.Context, roomID string, uid int64, online bool) error {
	if c.client == nil {
		return errors.New("grpc battle client not connected")
	}
	resp, err := c.client.UpdatePresence(ctx, &internalpb.UpdatePresenceReq{
		RoomId: roomID,
		Uid:    uid,
		Online: online,
	})
	if err != nil {
		return err
	}
	if resp.GetCode() != commonpb.ErrorCode_ERR_OK {
		return fmt.Errorf("update presence failed: code=%v", resp.GetCode())
	}
	return nil
}

func (c *GRPCBattleClient) RemoveRoom(ctx context.Context, roomID string) error {
	_, _ = ctx, roomID
	return nil
}

func (c *GRPCBattleClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		if c.cancelFunc != nil {
			c.cancelFunc()
		}
		if c.conn != nil {
			err = c.conn.Close()
		}
		c.wg.Wait()
	})
	return err
}

func fromProtoSnapshot(s *clientpb.RoomSnapshotNotify) *RoomSnapshot {
	if s == nil {
		return nil
	}
	out := &RoomSnapshot{
		RoomID:      s.GetRoomId(),
		MatchID:     s.GetMatchId(),
		State:       RoomStatePlaying,
		Mode:        GameMode(s.GetMode()),
		SeqVersion:  s.GetSeqVersion(),
		CurrentTurn: Side(s.GetCurrentTurn()),
		MoveCount:   s.GetMoveCount(),
		RedPlayer: PlayerView{
			UID:         s.GetRedPlayer().GetUid(),
			Nickname:    s.GetRedPlayer().GetNickname(),
			Online:      s.GetRedClock().GetOnline(),
			TotalLeftMs: s.GetRedClock().GetTotalLeftMs(),
			StepLeftMs:  s.GetRedClock().GetStepLeftMs(),
		},
		BlackPlayer: PlayerView{
			UID:         s.GetBlackPlayer().GetUid(),
			Nickname:    s.GetBlackPlayer().GetNickname(),
			Online:      s.GetBlackClock().GetOnline(),
			TotalLeftMs: s.GetBlackClock().GetTotalLeftMs(),
			StepLeftMs:  s.GetBlackClock().GetStepLeftMs(),
		},
		Pieces:              make([]VisiblePiece, 0, len(s.GetPieces())),
		RedCaptured:         make([]PieceType, 0, len(s.GetRedCaptured())),
		RedCapturedHidden:   make([]bool, 0, len(s.GetRedCapturedHidden())),
		BlackCaptured:       make([]PieceType, 0, len(s.GetBlackCaptured())),
		BlackCapturedHidden: make([]bool, 0, len(s.GetBlackCapturedHidden())),
	}
	if out.RedPlayer.UID == 0 || out.BlackPlayer.UID == 0 {
		out.State = RoomStateWaiting
	}
	for _, p := range s.GetPieces() {
		visType := PieceType(p.GetType())
		if p.GetIsHidden() {
			visType = PieceHidden
		}
		out.Pieces = append(out.Pieces, VisiblePiece{
			PieceID:  p.GetPieceId(),
			Side:     Side(p.GetSide()),
			Type:     visType,
			IsHidden: p.GetIsHidden(),
			Row:      p.GetPos().GetRow(),
			Col:      p.GetPos().GetCol(),
		})
	}
	for _, c := range s.GetRedCaptured() {
		out.RedCaptured = append(out.RedCaptured, PieceType(c))
	}
	out.RedCapturedHidden = append(out.RedCapturedHidden, s.GetRedCapturedHidden()...)
	for _, c := range s.GetBlackCaptured() {
		out.BlackCaptured = append(out.BlackCaptured, PieceType(c))
	}
	out.BlackCapturedHidden = append(out.BlackCapturedHidden, s.GetBlackCapturedHidden()...)
	return out
}
