package rpc

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// PikafishStartFEN is the standard Jieqi opening FEN accepted by Pikafish (jieqi_old).
const PikafishStartFEN = "xxxxkxxxx/9/1x5x1/x1x1x1x1x/9/9/X1X1X1X1X/1X5X1/9/XXXXKXXXX w R2A2C2P5N2B2r2a2c2p5n2b2 0 1"

const (
	boardRows = 10
	boardCols = 9
)

type jieqiPoolSpec struct {
	pieceType PieceType
	redChar   byte
	blackChar byte
	initial   int
}

// standardJieqiPool follows Pikafish jieqi_old PieceToChar order (R A C P N B).
var standardJieqiPool = []jieqiPoolSpec{
	{pieceType: PieceChariot, redChar: 'R', blackChar: 'r', initial: 2},
	{pieceType: PieceAdvisor, redChar: 'A', blackChar: 'a', initial: 2},
	{pieceType: PieceCannon, redChar: 'C', blackChar: 'c', initial: 2},
	{pieceType: PieceSoldier, redChar: 'P', blackChar: 'p', initial: 5},
	{pieceType: PieceHorse, redChar: 'N', blackChar: 'n', initial: 2},
	{pieceType: PieceElephant, redChar: 'B', blackChar: 'b', initial: 2},
}

// RoomSnapshotToPikafishFEN converts a Fog-of-War sanitized RoomSnapshot into
// a Pikafish jieqi_old FEN string. Hidden pieces are always emitted as 'X'/'x'
// and the unknown pool is computed strictly by subtracting publicly revealed
// pieces (on board and in captured lists) from the standard 15-piece pool.
func RoomSnapshotToPikafishFEN(snap *RoomSnapshot, sideToMove Side) string {
	if snap == nil {
		return PikafishStartFEN
	}

	var grid [boardRows][boardCols]byte
	redRevealed := make(map[PieceType]int, 6)
	blackRevealed := make(map[PieceType]int, 6)
	redHiddenOnBoard := 0
	blackHiddenOnBoard := 0

	for _, p := range snap.Pieces {
		if p.Row < 0 || p.Row >= boardRows || p.Col < 0 || p.Col >= boardCols {
			continue
		}
		if p.Side != SideRed && p.Side != SideBlack {
			continue
		}
		// Fog-of-War invariant: hidden pieces are never inspected for real identity.
		if p.IsHidden || p.Type == PieceHidden {
			if p.Side == SideRed {
				grid[p.Row][p.Col] = 'X'
				redHiddenOnBoard++
			} else {
				grid[p.Row][p.Col] = 'x'
				blackHiddenOnBoard++
			}
			continue
		}
		ch := pieceToFENChar(p.Side, p.Type)
		if ch == 0 {
			continue
		}
		grid[p.Row][p.Col] = ch
		if p.Type != PieceGeneral {
			if p.Side == SideRed {
				redRevealed[p.Type]++
			} else {
				blackRevealed[p.Type]++
			}
		}
	}

	// RedCaptured holds Black pieces captured by Red; BlackCaptured holds Red
	// pieces captured by Black. Under asymmetric Jieqi Fog-of-War, the viewer
	// only sees the real piece type for opponent hidden pieces it captured;
	// own hidden pieces captured by the opponent arrive as PieceHidden and are
	// skipped so they remain in the unknown pool.
	for _, pt := range snap.RedCaptured {
		if pt != PieceNone && pt != PieceHidden && pt != PieceGeneral {
			blackRevealed[pt]++
		}
	}
	for _, pt := range snap.BlackCaptured {
		if pt != PieceNone && pt != PieceHidden && pt != PieceGeneral {
			redRevealed[pt]++
		}
	}

	var b strings.Builder
	b.Grow(128)
	for r := 0; r < boardRows; r++ {
		if r > 0 {
			b.WriteByte('/')
		}
		empty := 0
		for c := 0; c < boardCols; c++ {
			ch := grid[r][c]
			if ch == 0 {
				empty++
				continue
			}
			if empty > 0 {
				b.WriteByte(byte('0' + empty))
				empty = 0
			}
			b.WriteByte(ch)
		}
		if empty > 0 {
			b.WriteByte(byte('0' + empty))
		}
	}

	turn := sideToMove
	if turn != SideRed && turn != SideBlack {
		turn = snap.CurrentTurn
	}
	if turn == SideBlack {
		b.WriteString(" b ")
	} else {
		b.WriteString(" w ")
	}

	var pool strings.Builder
	if redHiddenOnBoard > 0 {
		for _, spec := range standardJieqiPool {
			rem := spec.initial - redRevealed[spec.pieceType]
			if rem > 0 {
				pool.WriteByte(spec.redChar)
				pool.WriteByte(byte('0' + rem))
			}
		}
	}
	if blackHiddenOnBoard > 0 {
		for _, spec := range standardJieqiPool {
			rem := spec.initial - blackRevealed[spec.pieceType]
			if rem > 0 {
				pool.WriteByte(spec.blackChar)
				pool.WriteByte(byte('0' + rem))
			}
		}
	}
	if pool.Len() == 0 {
		b.WriteByte('-')
	} else {
		b.WriteString(pool.String())
	}

	fullmove := int(snap.MoveCount)/2 + 1
	if fullmove < 1 {
		fullmove = 1
	}
	fmt.Fprintf(&b, " 0 %d", fullmove)
	return b.String()
}

// MoveToUCI converts an internal Xiangqi Move (row 0..9 top-to-bottom, col 0..8)
// into a 4-character UCI coordinate string (e.g. (6,0)->(5,0) => "a3a4").
// Returns an empty string if any coordinate is out of bounds.
func MoveToUCI(m Move) string {
	if !isValidPos(m.From) || !isValidPos(m.To) {
		return ""
	}
	buf := [4]byte{
		byte('a' + m.From.Col),
		byte('0' + (9 - m.From.Row)),
		byte('a' + m.To.Col),
		byte('0' + (9 - m.To.Row)),
	}
	return string(buf[:])
}

// UCIToMove parses a 4-character UCI Xiangqi move string (e.g. "a3a4") into
// an internal Move (row 0..9 top-to-bottom, col 0..8 left-to-right).
func UCIToMove(uci string) (Move, error) {
	s := strings.TrimSpace(uci)
	if len(s) != 4 {
		return Move{}, fmt.Errorf("invalid uci move %q: expected 4 characters", uci)
	}
	fromCol := int32(s[0] - 'a')
	fromRank := int32(s[1] - '0')
	toCol := int32(s[2] - 'a')
	toRank := int32(s[3] - '0')
	if fromCol < 0 || fromCol >= boardCols || toCol < 0 || toCol >= boardCols ||
		fromRank < 0 || fromRank >= boardRows || toRank < 0 || toRank >= boardRows {
		return Move{}, fmt.Errorf("invalid uci move %q: coordinate out of range", uci)
	}
	mv := Move{
		From: Position{Row: 9 - fromRank, Col: fromCol},
		To:   Position{Row: 9 - toRank, Col: toCol},
	}
	if mv.From == mv.To {
		return Move{}, errors.New("invalid uci move: origin equals destination")
	}
	return mv, nil
}

// ScoreToRedWinrate converts a UCI engine score ("cp" or "mate") from the
// sideToMove's perspective into a Red winrate probability in [0, 1].
func ScoreToRedWinrate(scoreType string, scoreVal int, sideToMove Side) float32 {
	var redCentipawns float64
	switch scoreType {
	case "mate":
		if scoreVal > 0 {
			redCentipawns = 10000
		} else if scoreVal < 0 {
			redCentipawns = -10000
		} else {
			redCentipawns = 0
		}
	default:
		redCentipawns = float64(scoreVal)
	}
	if sideToMove == SideBlack {
		redCentipawns = -redCentipawns
	}
	// Smooth logistic mapping: ~400cp corresponds to ~73% win probability.
	prob := 1.0 / (1.0 + math.Exp(-redCentipawns/400.0))
	if prob < 0 {
		prob = 0
	}
	if prob > 1 {
		prob = 1
	}
	return float32(prob)
}

func pieceToFENChar(side Side, pt PieceType) byte {
	var ch byte
	switch pt {
	case PieceGeneral:
		ch = 'K'
	case PieceAdvisor:
		ch = 'A'
	case PieceElephant:
		ch = 'B'
	case PieceHorse:
		ch = 'N'
	case PieceChariot:
		ch = 'R'
	case PieceCannon:
		ch = 'C'
	case PieceSoldier:
		ch = 'P'
	case PieceHidden:
		ch = 'X'
	default:
		return 0
	}
	if side == SideBlack {
		ch = ch - 'A' + 'a'
	}
	return ch
}

func isValidPos(p Position) bool {
	return p.Row >= 0 && p.Row < boardRows && p.Col >= 0 && p.Col < boardCols
}
