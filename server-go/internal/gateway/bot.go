package gateway

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"

	"xiangqi-arena/internal/rpc"
)

const (
	boardRows = 10
	boardCols = 9

	defaultBotThinkMin = 1000 * time.Millisecond
	defaultBotThinkMax = 2000 * time.Millisecond
)

type botRunner struct {
	cancel context.CancelFunc
	wakeCh chan struct{}

	mu         sync.Mutex
	gen        uint64
	turnCancel context.CancelFunc

	opMu sync.Mutex
}

func (r *botRunner) currentGen() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gen
}

func (r *botRunner) startTurn(parent context.Context) (uint64, context.Context, context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.turnCancel != nil {
		r.turnCancel()
	}
	turnCtx, turnCancel := context.WithCancel(parent)
	r.turnCancel = turnCancel
	return r.gen, turnCtx, turnCancel
}

func (r *botRunner) endTurn(turnCancel context.CancelFunc) {
	turnCancel()
	r.mu.Lock()
	r.turnCancel = nil
	r.mu.Unlock()
}

func (r *botRunner) invalidateTurn() {
	r.mu.Lock()
	r.gen++
	cancel := r.turnCancel
	r.turnCancel = nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// beginBotUndo 递增当前房间 Bot 代际并立刻中断进行中的 AI 思考，同时持有 opMu
// 串行化悔棋与 AI 最终 SubmitMove，彻底防止 AI 旧思考结果在悔棋后脏落子。
func (s *Server) beginBotUndo(roomID string) func() {
	s.botMu.Lock()
	runner := s.bots[roomID]
	s.botMu.Unlock()
	if runner == nil {
		return func() {}
	}
	runner.invalidateTurn()
	runner.opMu.Lock()
	return func() {
		runner.opMu.Unlock()
	}
}

// startBotForRoom 为拟人化兜底 Bot 或 PvE 人机对局启动独立协程，并在终局或停机时严格回收。
func (s *Server) startBotForRoom(roomID string, botUID int64, botSide rpc.Side, difficulty rpc.AIDifficulty) {
	if s.battle == nil || roomID == "" || botUID == 0 {
		return
	}
	if difficulty < rpc.AIDifficultyEasy || difficulty > rpc.AIDifficultyMaster {
		difficulty = rpc.AIDifficultyMedium
	}

	botCtx, cancel := context.WithCancel(s.ctx)
	wakeCh := make(chan struct{}, 1)

	runner := &botRunner{cancel: cancel, wakeCh: wakeCh}

	s.botMu.Lock()
	if prev, ok := s.bots[roomID]; ok {
		prev.cancel()
	}
	s.bots[roomID] = runner
	s.botMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.cleanupBotEntry(roomID, runner)
		s.runBotLoop(botCtx, runner, roomID, botUID, botSide, difficulty)
	}()

	// 初始唤醒一次，防止首步若轮到 Bot 时遗漏。
	s.notifyBotTurn(roomID)
}

// ensureBotForRoom 在单次锁临界区内原子保证房间存在运行中的 Bot 协程；
// 若已存在则不会杀掉正在运行的 Bot，仅在 wakeIfRunning 为 true 时非阻塞唤醒。
func (s *Server) ensureBotForRoom(roomID string, botUID int64, botSide rpc.Side, difficulty rpc.AIDifficulty, wakeIfRunning bool) {
	if s.battle == nil || roomID == "" || botUID == 0 {
		return
	}
	if difficulty < rpc.AIDifficultyEasy || difficulty > rpc.AIDifficultyMaster {
		difficulty = rpc.AIDifficultyMedium
	}

	s.botMu.Lock()
	if existing, ok := s.bots[roomID]; ok && existing != nil {
		s.botMu.Unlock()
		if wakeIfRunning {
			select {
			case existing.wakeCh <- struct{}{}:
			default:
			}
		}
		return
	}
	botCtx, cancel := context.WithCancel(s.ctx)
	wakeCh := make(chan struct{}, 1)
	runner := &botRunner{cancel: cancel, wakeCh: wakeCh}
	s.bots[roomID] = runner
	s.botMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.cleanupBotEntry(roomID, runner)
		s.runBotLoop(botCtx, runner, roomID, botUID, botSide, difficulty)
	}()

	select {
	case runner.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Server) notifyBotTurn(roomID string) {
	s.botMu.Lock()
	runner, ok := s.bots[roomID]
	s.botMu.Unlock()
	if !ok || runner == nil {
		return
	}
	select {
	case runner.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Server) stopBotForRoom(roomID string) {
	s.botMu.Lock()
	runner, ok := s.bots[roomID]
	if ok {
		delete(s.bots, roomID)
	}
	s.botMu.Unlock()
	if ok && runner != nil {
		runner.invalidateTurn()
		runner.cancel()
		runner.opMu.Lock()
		runner.opMu.Unlock()
	}
}

func (s *Server) cleanupBotEntry(roomID string, runner *botRunner) {
	runner.cancel()
	s.botMu.Lock()
	if cur, ok := s.bots[roomID]; ok && cur == runner {
		// 仅删除自身，避免并发重用同名房间时误删新协程。
		delete(s.bots, roomID)
	}
	s.botMu.Unlock()
}

func (s *Server) runBotLoop(ctx context.Context, runner *botRunner, roomID string, botUID int64, botSide rpc.Side, difficulty rpc.AIDifficulty) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-runner.wakeCh:
		}

		startGen, turnCtx, turnCancel := runner.startTurn(ctx)

		reqCtx, reqCancel := context.WithTimeout(turnCtx, 3*time.Second)
		snap, err := s.battle.GetSnapshot(reqCtx, roomID, botUID)
		reqCancel()
		if err != nil || snap == nil || snap.State != rpc.RoomStatePlaying {
			runner.endTurn(turnCancel)
			if ctx.Err() != nil {
				return
			}
			if turnCtx.Err() != nil {
				continue
			}
			return
		}
		if snap.CurrentTurn != botSide {
			runner.endTurn(turnCancel)
			continue
		}

		thinkStart := time.Now()
		targetDelay := s.nextBotThinkDelay()

		// 优先调用揭棋 AI 引擎（如 PikaJieQi，严格仅接收脱敏快照），失败或未挂载时回退本地兜底策略。
		var candidates []rpc.Move
		if s.ai != nil {
			budgetMs, workers := s.aiSearchParams(difficulty)
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(turnCtx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        roomID,
				Snapshot:      snap,
				AISide:        botSide,
				Difficulty:    difficulty,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: workers,
				Priority:      rpc.AIPriorityRealtime,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil {
				candidates = append(candidates, aiRes.BestMove)
			}
		}

		// 补足拟人化思考延迟（默认 1.0s ~ 2.0s），响应退出或悔棋中断信号不阻塞关服。
		if turnCtx.Err() == nil {
			if remaining := targetDelay - time.Since(thinkStart); remaining > 0 {
				timer := time.NewTimer(remaining)
				select {
				case <-turnCtx.Done():
					timer.Stop()
				case <-timer.C:
				}
			}
		}

		aborted := turnCtx.Err() != nil
		runner.endTurn(turnCancel)
		if ctx.Err() != nil {
			return
		}
		if aborted || runner.currentGen() != startGen {
			continue
		}

		var (
			gameOverInfo *rpc.GameOverInfo
			stopLoop     bool
		)
		func() {
			runner.opMu.Lock()
			defer runner.opMu.Unlock()

			if ctx.Err() != nil {
				stopLoop = true
				return
			}
			if runner.currentGen() != startGen {
				return
			}

			// 思考结束后重新拉取脱敏快照，确保房间仍在进行且仍轮到 AI。
			snapCtx, snapCancel := context.WithTimeout(ctx, 3*time.Second)
			latest, snapErr := s.battle.GetSnapshot(snapCtx, roomID, botUID)
			snapCancel()
			if snapErr != nil || latest == nil || latest.State != rpc.RoomStatePlaying {
				stopLoop = true
				return
			}
			if latest.CurrentTurn != botSide {
				return
			}

			allCandidates := append(candidates, generateBotCandidateMoves(latest, botSide)...)
			moved := false
			for _, mv := range allCandidates {
				if ctx.Err() != nil {
					stopLoop = true
					return
				}
				if runner.currentGen() != startGen {
					return
				}
				mvCtx, mvCancel := context.WithTimeout(ctx, 3*time.Second)
				moveStart := time.Now()
				outcome, mvErr := s.battle.SubmitMove(mvCtx, roomID, botUID, mv)
				mvCancel()
				s.observeMoveMetric(roomID, latest.Mode, time.Since(moveStart), mvErr == nil)
				if mvErr != nil {
					// C++ 权威引擎拒绝（如送将/将帅对面）时自动尝试下一候选走法。
					continue
				}
				if ctx.Err() != nil || runner.currentGen() != startGen {
					stopLoop = true
					return
				}

				moved = true
				s.attachSnapshotSkins(ctx, outcome.Snapshot)
				s.recordReplayMove(roomID, botUID, botSide, mv, outcome)
				s.broadcastMoveOutcome(ctx, roomID, botUID, 0, mv, outcome)

				if outcome.GameOver {
					redUID, blackUID := s.playersOfRoom(roomID)
					matchID := latest.MatchID
					if outcome.Snapshot != nil {
						if outcome.Snapshot.MatchID != "" {
							matchID = outcome.Snapshot.MatchID
						}
						if redUID == 0 {
							redUID = outcome.Snapshot.RedPlayer.UID
						}
						if blackUID == 0 {
							blackUID = outcome.Snapshot.BlackPlayer.UID
						}
					}
					if redUID == 0 {
						redUID = latest.RedPlayer.UID
					}
					if blackUID == 0 {
						blackUID = latest.BlackPlayer.UID
					}
					gameOverInfo = &rpc.GameOverInfo{
						RoomID:   roomID,
						MatchID:  matchID,
						RedUID:   redUID,
						BlackUID: blackUID,
						Winner:   outcome.Winner,
						Reason:   outcome.Reason,
					}
					stopLoop = true
				}
				break
			}

			if !moved {
				// 无合法候选步（或对局已结束），退出避免空转。
				stopLoop = true
			}
		}()

		if gameOverInfo != nil && ctx.Err() == nil && runner.currentGen() == startGen {
			s.emitGameOver(*gameOverInfo)
		}
		if stopLoop {
			return
		}
	}
}

func (s *Server) aiSearchParams(difficulty rpc.AIDifficulty) (budgetMs int32, workers int32) {
	switch difficulty {
	case rpc.AIDifficultyEasy:
		budgetMs, workers = 120, 1
	case rpc.AIDifficultyMaster:
		budgetMs, workers = 1500, 4
	default:
		budgetMs, workers = 500, 2
	}
	if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
		budgetMs = s.aiTimeBudgetMs
	}
	return budgetMs, workers
}

func (s *Server) nextBotThinkDelay() time.Duration {
	minD := s.botThinkMin
	maxD := s.botThinkMax
	if minD <= 0 {
		minD = defaultBotThinkMin
	}
	if maxD < minD {
		maxD = minD
	}
	span := maxD - minD
	if span <= 0 {
		return minD
	}
	return minD + time.Duration(rand.Int64N(int64(span)+1))
}

// generateBotCandidateMoves 严格基于 C++ 下发的脱敏快照生成候选走法。
// 对于未翻暗子仅依据公开初始站位推算规则，绝不读取或依赖任何暗子真实身份。
func generateBotCandidateMoves(snap *rpc.RoomSnapshot, side rpc.Side) []rpc.Move {
	if snap == nil {
		return nil
	}
	var grid [boardRows][boardCols]*rpc.VisiblePiece
	for i := range snap.Pieces {
		p := &snap.Pieces[i]
		if inBoard(p.Row, p.Col) {
			grid[p.Row][p.Col] = p
		}
	}

	var captures []rpc.Move
	var reveals []rpc.Move
	var quiet []rpc.Move

	for i := range snap.Pieces {
		p := &snap.Pieces[i]
		if p.Side != side || !inBoard(p.Row, p.Col) {
			continue
		}
		moveType := p.Type
		if p.IsHidden || moveType == rpc.PieceHidden {
			moveType = initialSlotPieceType(p.Side, p.Row, p.Col)
		}
		if moveType == rpc.PieceNone || moveType == rpc.PieceHidden {
			continue
		}

		targets := pseudoLegalTargets(&grid, p, moveType)
		for _, to := range targets {
			mv := rpc.Move{
				From: rpc.Position{Row: p.Row, Col: p.Col},
				To:   to,
			}
			dst := grid[to.Row][to.Col]
			switch {
			case dst != nil && dst.Side != side:
				captures = append(captures, mv)
			case p.IsHidden:
				reveals = append(reveals, mv)
			default:
				quiet = append(quiet, mv)
			}
		}
	}

	shuffleMoves(captures)
	shuffleMoves(reveals)
	shuffleMoves(quiet)

	all := make([]rpc.Move, 0, len(captures)+len(reveals)+len(quiet))
	all = append(all, captures...)
	all = append(all, reveals...)
	all = append(all, quiet...)
	return all
}

func shuffleMoves(moves []rpc.Move) {
	rand.Shuffle(len(moves), func(i, j int) {
		moves[i], moves[j] = moves[j], moves[i]
	})
}

func inBoard(row, col int32) bool {
	return row >= 0 && row < boardRows && col >= 0 && col < boardCols
}

func inPalace(side rpc.Side, row, col int32) bool {
	if col < 3 || col > 5 {
		return false
	}
	if side == rpc.SideRed {
		return row >= 7 && row <= 9
	}
	return row >= 0 && row <= 2
}

func hasCrossedRiver(side rpc.Side, row int32) bool {
	if side == rpc.SideRed {
		return row <= 4
	}
	return row >= 5
}

func initialSlotPieceType(side rpc.Side, row, col int32) rpc.PieceType {
	r := row
	if side == rpc.SideBlack {
		r = 9 - row
	}
	switch r {
	case 9:
		switch col {
		case 0, 8:
			return rpc.PieceChariot
		case 1, 7:
			return rpc.PieceHorse
		case 2, 6:
			return rpc.PieceElephant
		case 3, 5:
			return rpc.PieceAdvisor
		case 4:
			return rpc.PieceGeneral
		}
	case 7:
		if col == 1 || col == 7 {
			return rpc.PieceCannon
		}
	case 6:
		if col%2 == 0 {
			return rpc.PieceSoldier
		}
	}
	return rpc.PieceNone
}

func pseudoLegalTargets(grid *[boardRows][boardCols]*rpc.VisiblePiece, p *rpc.VisiblePiece, moveType rpc.PieceType) []rpc.Position {
	var out []rpc.Position
	addIfValid := func(r, c int32) {
		if !inBoard(r, c) {
			return
		}
		if dst := grid[r][c]; dst != nil && dst.Side == p.Side {
			return
		}
		out = append(out, rpc.Position{Row: r, Col: c})
	}

	switch moveType {
	case rpc.PieceGeneral:
		dirs := [4][2]int32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
		for _, d := range dirs {
			nr, nc := p.Row+d[0], p.Col+d[1]
			if inPalace(p.Side, nr, nc) {
				addIfValid(nr, nc)
			}
		}

	case rpc.PieceAdvisor:
		dirs := [4][2]int32{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
		for _, d := range dirs {
			nr, nc := p.Row+d[0], p.Col+d[1]
			if !inBoard(nr, nc) {
				continue
			}
			// 暗仕初位须走九宫内斜步，明仕在揭棋中可出九宫。
			if p.IsHidden && !inPalace(p.Side, nr, nc) {
				continue
			}
			addIfValid(nr, nc)
		}

	case rpc.PieceElephant:
		dirs := [4][2]int32{{-2, -2}, {-2, 2}, {2, -2}, {2, 2}}
		for _, d := range dirs {
			nr, nc := p.Row+d[0], p.Col+d[1]
			er, ec := p.Row+d[0]/2, p.Col+d[1]/2
			if !inBoard(nr, nc) || grid[er][ec] != nil {
				continue
			}
			if p.IsHidden && hasCrossedRiver(p.Side, nr) {
				continue
			}
			addIfValid(nr, nc)
		}

	case rpc.PieceHorse:
		steps := [8][4]int32{
			{-2, -1, -1, 0}, {-2, 1, -1, 0},
			{2, -1, 1, 0}, {2, 1, 1, 0},
			{-1, -2, 0, -1}, {1, -2, 0, -1},
			{-1, 2, 0, 1}, {1, 2, 0, 1},
		}
		for _, st := range steps {
			nr, nc := p.Row+st[0], p.Col+st[1]
			lr, lc := p.Row+st[2], p.Col+st[3]
			if inBoard(nr, nc) && inBoard(lr, lc) && grid[lr][lc] == nil {
				addIfValid(nr, nc)
			}
		}

	case rpc.PieceChariot:
		dirs := [4][2]int32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
		for _, d := range dirs {
			for nr, nc := p.Row+d[0], p.Col+d[1]; inBoard(nr, nc); nr, nc = nr+d[0], nc+d[1] {
				dst := grid[nr][nc]
				if dst == nil {
					out = append(out, rpc.Position{Row: nr, Col: nc})
					continue
				}
				if dst.Side != p.Side {
					out = append(out, rpc.Position{Row: nr, Col: nc})
				}
				break
			}
		}

	case rpc.PieceCannon:
		dirs := [4][2]int32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
		for _, d := range dirs {
			screened := false
			for nr, nc := p.Row+d[0], p.Col+d[1]; inBoard(nr, nc); nr, nc = nr+d[0], nc+d[1] {
				dst := grid[nr][nc]
				if !screened {
					if dst == nil {
						out = append(out, rpc.Position{Row: nr, Col: nc})
					} else {
						screened = true
					}
					continue
				}
				if dst != nil {
					if dst.Side != p.Side {
						out = append(out, rpc.Position{Row: nr, Col: nc})
					}
					break
				}
			}
		}

	case rpc.PieceSoldier:
		forward := int32(-1)
		if p.Side == rpc.SideBlack {
			forward = 1
		}
		addIfValid(p.Row+forward, p.Col)
		if hasCrossedRiver(p.Side, p.Row) {
			addIfValid(p.Row, p.Col-1)
			addIfValid(p.Row, p.Col+1)
		}
	}

	return out
}
