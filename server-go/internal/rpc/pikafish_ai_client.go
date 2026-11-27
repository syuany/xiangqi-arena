package rpc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultPikafishHashMB   = 64
	pikafishInitTimeout     = 5 * time.Second
	pikafishStopGracePeriod = 800 * time.Millisecond
)

// DefaultPikafishBinary locates a PikaJieQi executable via PIKAFISH_BIN or
// common workspace build paths. Returns empty string if not found.
func DefaultPikafishBinary() string {
	if v := strings.TrimSpace(os.Getenv("PIKAFISH_BIN")); v != "" {
		return v
	}
	name := "PikaJieQi"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidates := []string{
		filepath.Join("third_party", "pikafish-jieqi", "src", name),
		filepath.Join("..", "third_party", "pikafish-jieqi", "src", name),
		filepath.Join("..", "..", "..", "third_party", "pikafish-jieqi", "src", name),
		filepath.Join(".", name),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return ""
}

// PikafishOption configures optional parameters of PikafishAIClient.
type PikafishOption func(*PikafishAIClient)

// WithPikafishHashMB sets the UCI Hash table size in megabytes.
func WithPikafishHashMB(mb int) PikafishOption {
	return func(c *PikafishAIClient) {
		if mb > 0 {
			c.hashMB = mb
		}
	}
}

// WithPikafishArgs overrides extra command-line arguments passed when spawning
// the UCI binary (primarily useful for test scripts).
func WithPikafishArgs(args ...string) PikafishOption {
	return func(c *PikafishAIClient) {
		c.args = append([]string(nil), args...)
	}
}

type uciProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	lines  chan string
	stopCh chan struct{}
	done   chan struct{}

	killOnce sync.Once
}

func startUCIProcess(binPath string, args []string) (*uciProcess, error) {
	cmd := exec.Command(binPath, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("pikafish stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("pikafish stdout pipe: %w", err)
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start pikafish (%s): %w", binPath, err)
	}

	p := &uciProcess{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		lines:  make(chan string, 256),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}
	go p.readLoop()
	return p, nil
}

func (p *uciProcess) readLoop() {
	defer close(p.lines)
	defer close(p.done)

	scanner := bufio.NewScanner(p.stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		select {
		case p.lines <- line:
		case <-p.stopCh:
			return
		}
	}
}

func (p *uciProcess) send(cmd string) error {
	_, err := io.WriteString(p.stdin, cmd+"\n")
	return err
}

func (p *uciProcess) shutdown(graceful bool) {
	p.killOnce.Do(func() {
		close(p.stopCh)
		if graceful {
			_ = p.send("quit")
		}
		_ = p.stdin.Close()
		select {
		case <-p.done:
		case <-time.After(500 * time.Millisecond):
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			<-p.done
		}
		_ = p.stdout.Close()
		waitDone := make(chan struct{})
		go func() {
			_ = p.cmd.Wait()
			close(waitDone)
		}()
		select {
		case <-waitDone:
		case <-time.After(500 * time.Millisecond):
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			<-waitDone
		}
	})
}

// PikafishAIClient manages a persistent Pikafish (jieqi_old) UCI subprocess
// implementing AIBackend with serialized requests, difficulty-scaled search
// budgets, context-aware stop handling, and automatic crash recovery.
type PikafishAIClient struct {
	binPath string
	args    []string
	hashMB  int

	mu            sync.Mutex
	closed        bool
	proc          *uciProcess
	activeThreads int
}

// NewPikafishAIClient launches and initializes a persistent Pikafish UCI client.
func NewPikafishAIClient(binPath string, opts ...PikafishOption) (*PikafishAIClient, error) {
	if strings.TrimSpace(binPath) == "" {
		binPath = DefaultPikafishBinary()
	}
	if strings.TrimSpace(binPath) == "" {
		return nil, errors.New("pikafish binary path is empty")
	}
	c := &PikafishAIClient{
		binPath: binPath,
		hashMB:  defaultPikafishHashMB,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	initCtx, cancel := context.WithTimeout(context.Background(), pikafishInitTimeout)
	defer cancel()

	c.mu.Lock()
	err := c.ensureStartedLocked(initCtx)
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Target returns a human-readable descriptor of the Pikafish engine backend.
func (c *PikafishAIClient) Target() string {
	return "pikafish://" + c.binPath
}

// ComputeAIMove computes the best legal Jieqi move from a Fog-of-War sanitized
// RoomSnapshot using Pikafish jieqi_old over UCI.
func (c *PikafishAIClient) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	if req.Snapshot == nil {
		return nil, errors.New("sanitized snapshot is required for pikafish ComputeAIMove")
	}
	side := req.AISide
	if side == SideNone {
		side = req.Snapshot.CurrentTurn
	}
	if side != SideRed && side != SideBlack {
		side = SideRed
	}
	fen := RoomSnapshotToPikafishFEN(req.Snapshot, side)
	threads, goCmd := buildPikafishSearchSpec(req.Difficulty, req.TimeBudgetMs, req.WorkerThreads)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, errors.New("pikafish ai client closed")
	}

	res, err := c.searchLocked(ctx, fen, side, threads, goCmd)
	if err == nil {
		return res, nil
	}
	// Do not auto-restart and retry if caller already cancelled the context.
	if ctx.Err() != nil || c.closed {
		return nil, err
	}

	// Process crashed or produced an unexpected EOF: restart once and retry.
	c.resetProcessLocked(false)
	if restartErr := c.ensureStartedLocked(ctx); restartErr != nil {
		return nil, fmt.Errorf("pikafish restart failed after %v: %w", err, restartErr)
	}
	return c.searchLocked(ctx, fen, side, threads, goCmd)
}

// EvaluateReplay computes per-ply Red winrate estimates in [0, 1] by replaying
// the sanitized move sequence on a Fog-of-War board and running shallow UCI
// evaluations after each ply.
func (c *PikafishAIClient) EvaluateReplay(ctx context.Context, mode GameMode, moves []Move, revealed []PieceType) ([]float32, error) {
	_ = mode
	snap := buildInitialSanitizedJieqiSnapshot()
	winrates := make([]float32, 0, len(moves)+1)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, errors.New("pikafish ai client closed")
	}

	evalSnap := func(s *RoomSnapshot, side Side) (float32, error) {
		fen := RoomSnapshotToPikafishFEN(s, side)
		res, err := c.searchLocked(ctx, fen, side, 1, "go depth 2")
		if err != nil {
			if ctx.Err() != nil || c.closed {
				return 0.5, err
			}
			c.resetProcessLocked(false)
			if rErr := c.ensureStartedLocked(ctx); rErr != nil {
				return 0.5, rErr
			}
			res, err = c.searchLocked(ctx, fen, side, 1, "go depth 2")
			if err != nil {
				return 0.5, err
			}
		}
		return res.WinrateEstimate, nil
	}

	wr, err := evalSnap(snap, SideRed)
	if err != nil {
		return nil, err
	}
	winrates = append(winrates, wr)

	for i, mv := range moves {
		var rev PieceType
		if i < len(revealed) {
			rev = revealed[i]
		}
		applySanitizedReplayMove(snap, mv, rev)
		wr, err := evalSnap(snap, snap.CurrentTurn)
		if err != nil {
			return nil, err
		}
		winrates = append(winrates, wr)
	}
	return winrates, nil
}

// Close gracefully sends "quit" to the Pikafish subprocess and reaps it.
func (c *PikafishAIClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.resetProcessLocked(true)
	return nil
}

func (c *PikafishAIClient) ensureStartedLocked(ctx context.Context) error {
	if c.proc != nil {
		select {
		case <-c.proc.done:
			c.resetProcessLocked(false)
		default:
			return nil
		}
	}

	proc, err := startUCIProcess(c.binPath, c.args)
	if err != nil {
		return err
	}
	c.proc = proc
	c.activeThreads = 0

	if err := proc.send("uci"); err != nil {
		c.resetProcessLocked(false)
		return fmt.Errorf("send uci: %w", err)
	}
	if err := waitForToken(ctx, proc, "uciok"); err != nil {
		c.resetProcessLocked(false)
		return fmt.Errorf("wait uciok: %w", err)
	}
	if err := proc.send(fmt.Sprintf("setoption name Hash value %d", c.hashMB)); err != nil {
		c.resetProcessLocked(false)
		return fmt.Errorf("set Hash option: %w", err)
	}
	if err := proc.send("isready"); err != nil {
		c.resetProcessLocked(false)
		return fmt.Errorf("send isready: %w", err)
	}
	if err := waitForToken(ctx, proc, "readyok"); err != nil {
		c.resetProcessLocked(false)
		return fmt.Errorf("wait readyok: %w", err)
	}
	return nil
}

func (c *PikafishAIClient) resetProcessLocked(graceful bool) {
	if c.proc != nil {
		c.proc.shutdown(graceful)
		c.proc = nil
	}
	c.activeThreads = 0
}

func (c *PikafishAIClient) searchLocked(ctx context.Context, fen string, side Side, threads int, goCmd string) (*AIMoveResult, error) {
	if err := c.ensureStartedLocked(ctx); err != nil {
		return nil, err
	}
	proc := c.proc

	if threads != c.activeThreads {
		if err := proc.send(fmt.Sprintf("setoption name Threads value %d", threads)); err != nil {
			c.resetProcessLocked(false)
			return nil, fmt.Errorf("set Threads option: %w", err)
		}
		if err := proc.send("isready"); err != nil {
			c.resetProcessLocked(false)
			return nil, fmt.Errorf("send isready after Threads: %w", err)
		}
		if err := waitForToken(ctx, proc, "readyok"); err != nil {
			c.resetProcessLocked(false)
			return nil, fmt.Errorf("wait readyok after Threads: %w", err)
		}
		c.activeThreads = threads
	}

	start := time.Now()
	if err := proc.send("position fen " + fen); err != nil {
		c.resetProcessLocked(false)
		return nil, fmt.Errorf("send position fen: %w", err)
	}
	if err := proc.send(goCmd); err != nil {
		c.resetProcessLocked(false)
		return nil, fmt.Errorf("send go command: %w", err)
	}

	var (
		depth     int32
		nodes     int64
		scoreType = "cp"
		scoreVal  = 0
		hasScore  bool
	)

	for {
		select {
		case line, ok := <-proc.lines:
			if !ok {
				return nil, errors.New("pikafish process exited unexpectedly")
			}
			if strings.HasPrefix(line, "info ") {
				parseUCIInfoLine(line, &depth, &nodes, &scoreType, &scoreVal, &hasScore)
				continue
			}
			if strings.HasPrefix(line, "bestmove ") {
				fields := strings.Fields(line)
				if len(fields) < 2 || fields[1] == "(none)" || fields[1] == "0000" {
					return nil, fmt.Errorf("pikafish returned no legal move (%q)", line)
				}
				mv, err := UCIToMove(fields[1])
				if err != nil {
					return nil, err
				}
				winrate := float32(0.5)
				if hasScore {
					winrate = ScoreToRedWinrate(scoreType, scoreVal, side)
				}
				elapsedMs := int32(time.Since(start).Milliseconds())
				if elapsedMs < 0 {
					elapsedMs = 0
				}
				return &AIMoveResult{
					BestMove:        mv,
					WinrateEstimate: winrate,
					SearchDepth:     depth,
					NodesSearched:   nodes,
					ElapsedMs:       elapsedMs,
				}, nil
			}
		case <-ctx.Done():
			_ = proc.send("stop")
			drainTimer := time.NewTimer(pikafishStopGracePeriod)
			drained := false
			for !drained {
				select {
				case line, ok := <-proc.lines:
					if !ok {
						drainTimer.Stop()
						c.resetProcessLocked(false)
						return nil, ctx.Err()
					}
					if strings.HasPrefix(line, "bestmove ") {
						drained = true
					}
				case <-drainTimer.C:
					// Engine did not settle quickly after stop; recycle cleanly.
					c.resetProcessLocked(false)
					return nil, ctx.Err()
				}
			}
			drainTimer.Stop()
			return nil, ctx.Err()
		}
	}
}

func waitForToken(ctx context.Context, proc *uciProcess, expected string) error {
	for {
		select {
		case line, ok := <-proc.lines:
			if !ok {
				return fmt.Errorf("pikafish exited before %s", expected)
			}
			if line == expected || strings.HasPrefix(line, expected+" ") {
				return nil
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func buildPikafishSearchSpec(diff AIDifficulty, timeBudgetMs int32, workerThreads int32) (threads int, goCmd string) {
	switch diff {
	case AIDifficultyEasy:
		threads = 1
		if timeBudgetMs > 0 && timeBudgetMs < 120 {
			goCmd = fmt.Sprintf("go depth 2 movetime %d", timeBudgetMs)
		} else {
			goCmd = "go depth 2"
		}
	case AIDifficultyMaster:
		threads = 4
		movetime := int32(1500)
		if timeBudgetMs > 0 {
			movetime = timeBudgetMs
		}
		goCmd = fmt.Sprintf("go movetime %d", movetime)
	default:
		threads = 2
		movetime := int32(500)
		if timeBudgetMs > 0 {
			movetime = timeBudgetMs
		}
		goCmd = fmt.Sprintf("go movetime %d", movetime)
	}
	if workerThreads > 0 && workerThreads <= 16 {
		threads = int(workerThreads)
	}
	return threads, goCmd
}

func parseUCIInfoLine(line string, depth *int32, nodes *int64, scoreType *string, scoreVal *int, hasScore *bool) {
	fields := strings.Fields(line)
	for i := 1; i < len(fields); i++ {
		switch fields[i] {
		case "depth":
			if i+1 < len(fields) {
				if v, err := strconv.Atoi(fields[i+1]); err == nil {
					*depth = int32(v)
				}
				i++
			}
		case "nodes":
			if i+1 < len(fields) {
				if v, err := strconv.ParseInt(fields[i+1], 10, 64); err == nil {
					*nodes = v
				}
				i++
			}
		case "score":
			if i+2 < len(fields) && (fields[i+1] == "cp" || fields[i+1] == "mate") {
				if v, err := strconv.Atoi(fields[i+2]); err == nil {
					*scoreType = fields[i+1]
					*scoreVal = v
					*hasScore = true
				}
				i += 2
			}
		}
	}
}

func buildInitialSanitizedJieqiSnapshot() *RoomSnapshot {
	redHiddenSlots := [][2]int32{
		{9, 0}, {9, 1}, {9, 2}, {9, 3}, {9, 5}, {9, 6}, {9, 7}, {9, 8},
		{7, 1}, {7, 7},
		{6, 0}, {6, 2}, {6, 4}, {6, 6}, {6, 8},
	}
	pieces := make([]VisiblePiece, 0, 32)
	id := int32(1)
	pieces = append(pieces,
		VisiblePiece{PieceID: id, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
		VisiblePiece{PieceID: id + 1, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 4},
	)
	id += 2
	for _, slot := range redHiddenSlots {
		pieces = append(pieces, VisiblePiece{
			PieceID: id, Side: SideRed, Type: PieceHidden, IsHidden: true, Row: slot[0], Col: slot[1],
		})
		id++
		pieces = append(pieces, VisiblePiece{
			PieceID: id, Side: SideBlack, Type: PieceHidden, IsHidden: true, Row: 9 - slot[0], Col: slot[1],
		})
		id++
	}
	return &RoomSnapshot{
		Mode:        GameModeJieqi,
		CurrentTurn: SideRed,
		Pieces:      pieces,
	}
}

func applySanitizedReplayMove(snap *RoomSnapshot, mv Move, revealed PieceType) {
	if snap == nil {
		return
	}
	var movedIdx = -1
	var capturedIdx = -1
	for i := range snap.Pieces {
		p := &snap.Pieces[i]
		if p.Row == mv.From.Row && p.Col == mv.From.Col {
			movedIdx = i
		} else if p.Row == mv.To.Row && p.Col == mv.To.Col {
			capturedIdx = i
		}
	}
	if movedIdx < 0 {
		return
	}
	moverSide := snap.Pieces[movedIdx].Side
	if capturedIdx >= 0 {
		capPiece := snap.Pieces[capturedIdx]
		capType := capPiece.Type
		if capPiece.IsHidden {
			capType = PieceHidden
		}
		if moverSide == SideRed {
			snap.RedCaptured = append(snap.RedCaptured, capType)
		} else {
			snap.BlackCaptured = append(snap.BlackCaptured, capType)
		}
	}

	snap.Pieces[movedIdx].Row = mv.To.Row
	snap.Pieces[movedIdx].Col = mv.To.Col
	if snap.Pieces[movedIdx].IsHidden && revealed != PieceNone && revealed != PieceHidden {
		snap.Pieces[movedIdx].IsHidden = false
		snap.Pieces[movedIdx].Type = revealed
	}
	if capturedIdx >= 0 {
		snap.Pieces = append(snap.Pieces[:capturedIdx], snap.Pieces[capturedIdx+1:]...)
	}

	snap.MoveCount++
	if snap.CurrentTurn == SideRed {
		snap.CurrentTurn = SideBlack
	} else {
		snap.CurrentTurn = SideRed
	}
}
