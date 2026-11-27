//go:build grpcproto

package rpc

import (
	"context"
	"errors"
	"fmt"
	"sync"

	commonpb "xiangqi-arena/gen/common"
	internalpb "xiangqi-arena/gen/internalpb"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// GRPCAIClient connects Go Gateway/Lobby to the Linux C++ ChessAIService (:50052).
type GRPCAIClient struct {
	target    string
	conn      *grpc.ClientConn
	client    internalpb.ChessAIServiceClient
	closeOnce sync.Once
}

// NewGRPCAIClient creates a GRPCAIClient for target, returning a safe degraded
// client if dialing fails so callers can inspect errors per RPC.
func NewGRPCAIClient(target string) *GRPCAIClient {
	c, err := DialGRPCAIClient(target)
	if err != nil {
		return &GRPCAIClient{target: target}
	}
	return c
}

// DialGRPCAIClient dials the C++ ChessAIService gRPC server at target.
func DialGRPCAIClient(target string) (*GRPCAIClient, error) {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial ai grpc (%s): %w", target, err)
	}
	return &GRPCAIClient{
		target: target,
		conn:   conn,
		client: internalpb.NewChessAIServiceClient(conn),
	}, nil
}

// Target returns the configured gRPC address of the AI service.
func (c *GRPCAIClient) Target() string {
	return c.target
}

// ComputeAIMove sends only sanitized visible pieces and captured pools to the
// C++ ChessAIService and returns its computed best move.
func (c *GRPCAIClient) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	if c.client == nil {
		return nil, errors.New("grpc ai client not connected")
	}
	if req.Snapshot == nil {
		return nil, errors.New("sanitized snapshot is required for gRPC ComputeAIMove")
	}

	diff := req.Difficulty
	if diff < AIDifficultyEasy || diff > AIDifficultyMaster {
		diff = AIDifficultyMedium
	}
	budget := req.TimeBudgetMs
	if budget <= 0 {
		budget = 800
	}
	mode := req.Snapshot.Mode
	if mode == 0 {
		mode = GameModeJieqi
	}
	aiSide := req.AISide
	if aiSide == SideNone {
		aiSide = req.Snapshot.CurrentTurn
	}

	pbReq := &internalpb.ComputeBestMoveReq{
		Mode:          commonpb.GameMode(mode),
		AiSide:        commonpb.Side(aiSide),
		Difficulty:    int32(diff),
		TimeBudgetMs:  budget,
		VisiblePieces: make([]*commonpb.Piece, 0, len(req.Snapshot.Pieces)),
		RedCaptured:   make([]commonpb.PieceType, 0, len(req.Snapshot.RedCaptured)),
		BlackCaptured: make([]commonpb.PieceType, 0, len(req.Snapshot.BlackCaptured)),
	}
	for _, p := range req.Snapshot.Pieces {
		// Enforce Fog-of-War sanitization before sending over gRPC.
		pType := commonpb.PieceType(p.Type)
		if p.IsHidden {
			pType = commonpb.PieceType_PIECE_HIDDEN
		}
		pbReq.VisiblePieces = append(pbReq.VisiblePieces, &commonpb.Piece{
			PieceId:  p.PieceID,
			Side:     commonpb.Side(p.Side),
			Type:     pType,
			IsHidden: p.IsHidden,
			Pos:      &commonpb.Position{Row: p.Row, Col: p.Col},
		})
	}
	for _, t := range req.Snapshot.RedCaptured {
		pbReq.RedCaptured = append(pbReq.RedCaptured, commonpb.PieceType(t))
	}
	for _, t := range req.Snapshot.BlackCaptured {
		pbReq.BlackCaptured = append(pbReq.BlackCaptured, commonpb.PieceType(t))
	}

	resp, err := c.client.ComputeBestMove(ctx, pbReq)
	if err != nil {
		return nil, err
	}
	bm := resp.GetBestMove()
	if bm == nil || bm.GetFrom() == nil || bm.GetTo() == nil {
		return nil, errors.New("ai service returned empty move")
	}
	return &AIMoveResult{
		BestMove: Move{
			From: Position{Row: bm.GetFrom().GetRow(), Col: bm.GetFrom().GetCol()},
			To:   Position{Row: bm.GetTo().GetRow(), Col: bm.GetTo().GetCol()},
		},
		WinrateEstimate: resp.GetWinrateEstimate(),
		SearchDepth:     resp.GetSearchDepth(),
		NodesSearched:   resp.GetNodesSearched(),
		ElapsedMs:       resp.GetElapsedMs(),
	}, nil
}

// EvaluateReplay requests per-ply Red winrate estimates for a move history.
func (c *GRPCAIClient) EvaluateReplay(ctx context.Context, mode GameMode, moves []Move, revealed []PieceType) ([]float32, error) {
	if c.client == nil {
		return nil, errors.New("grpc ai client not connected")
	}
	if mode == 0 {
		mode = GameModeJieqi
	}
	pbReq := &internalpb.EvaluateReplayReq{
		Mode:           commonpb.GameMode(mode),
		Moves:          make([]*commonpb.Move, 0, len(moves)),
		RevealedPieces: make([]commonpb.PieceType, 0, len(revealed)),
	}
	for _, m := range moves {
		pbReq.Moves = append(pbReq.Moves, &commonpb.Move{
			From: &commonpb.Position{Row: m.From.Row, Col: m.From.Col},
			To:   &commonpb.Position{Row: m.To.Row, Col: m.To.Col},
		})
	}
	for _, r := range revealed {
		pbReq.RevealedPieces = append(pbReq.RevealedPieces, commonpb.PieceType(r))
	}
	resp, err := c.client.EvaluateReplay(ctx, pbReq)
	if err != nil {
		return nil, err
	}
	return resp.GetRedWinratePerPly(), nil
}

// Close closes the underlying gRPC client connection.
func (c *GRPCAIClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		if c.conn != nil {
			err = c.conn.Close()
		}
	})
	return err
}
