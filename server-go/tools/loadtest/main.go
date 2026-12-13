package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// WebSocket 指令号（与 internal/gateway/protocol.go 对齐）。
const (
	cmdLoginReq           uint32 = 101
	cmdLoginResp          uint32 = 102
	cmdHeartbeatReq       uint32 = 103
	cmdHeartbeatResp      uint32 = 104
	cmdMatchStartReq      uint32 = 201
	cmdMatchFoundNotify   uint32 = 205
	cmdChatSendReq        uint32 = 210
	cmdRoomCreateReq      uint32 = 300
	cmdRoomJoinReq        uint32 = 301
	cmdRoomSnapshotNotify uint32 = 302
	cmdMoveReq            uint32 = 303
	cmdMoveBroadcast      uint32 = 304
	cmdResignReq          uint32 = 305
	cmdGameOverNotify     uint32 = 308
	cmdHintReq            uint32 = 311
	cmdHintResp           uint32 = 312
	cmdLeaveRoomReq       uint32 = 317
)

type envelope struct {
	Cmd         uint32          `json:"cmd"`
	Seq         uint64          `json:"seq,omitempty"`
	TimestampMs int64           `json:"timestamp_ms"`
	Code        int32           `json:"code"`
	Message     string          `json:"message,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

type pos struct {
	Row int32 `json:"row"`
	Col int32 `json:"col"`
}

type latencyRecorder struct {
	mu      sync.Mutex
	samples []float64 // milliseconds
}

func (r *latencyRecorder) Record(d time.Duration) {
	ms := float64(d.Microseconds()) / 1000.0
	r.mu.Lock()
	r.samples = append(r.samples, ms)
	r.mu.Unlock()
}

func (r *latencyRecorder) Summary(label string, elapsed time.Duration) string {
	r.mu.Lock()
	cp := make([]float64, len(r.samples))
	copy(cp, r.samples)
	r.mu.Unlock()

	if len(cp) == 0 {
		return fmt.Sprintf("  %-14s count=0", label)
	}
	sort.Float64s(cp)
	var sum float64
	for _, v := range cp {
		sum += v
	}
	avg := sum / float64(len(cp))
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p/100.0*float64(len(cp)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(cp) {
			idx = len(cp) - 1
		}
		return cp[idx]
	}
	rate := float64(len(cp)) / math.Max(elapsed.Seconds(), 0.001)
	return fmt.Sprintf(
		"  %-14s count=%-6d rate=%7.1f/s  avg=%6.2fms  p50=%6.2fms  p90=%6.2fms  p95=%6.2fms  p99=%6.2fms  max=%7.2fms",
		label, len(cp), rate, avg, pct(50), pct(90), pct(95), pct(99), cp[len(cp)-1],
	)
}

type wsClient struct {
	conn *websocket.Conn
	seq  atomic.Uint64
	mu   sync.Mutex
}

func dialWS(ctx context.Context, rawURL string) (*wsClient, error) {
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return &wsClient{conn: conn}, nil
}

func (c *wsClient) Close() {
	_ = c.conn.Close()
}

func (c *wsClient) Send(cmd uint32, payload any) (uint64, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, err
		}
		raw = b
	}
	seq := c.seq.Add(1)
	env := envelope{
		Cmd:         cmd,
		Seq:         seq,
		TimestampMs: time.Now().UnixMilli(),
		Payload:     raw,
	}
	b, err := json.Marshal(env)
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err = c.conn.WriteMessage(websocket.TextMessage, b)
	c.mu.Unlock()
	return seq, err
}

func (c *wsClient) ReadUntil(deadline time.Time, match func(*envelope) bool) (*envelope, error) {
	for {
		_ = c.conn.SetReadDeadline(deadline)
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		var env envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if match(&env) {
			return &env, nil
		}
	}
}

func (c *wsClient) LoginGuest(nickname string) (int64, time.Duration, error) {
	start := time.Now()
	if _, err := c.Send(cmdLoginReq, map[string]any{
		"is_guest": true,
		"nickname": nickname,
	}); err != nil {
		return 0, 0, err
	}
	env, err := c.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
		return e.Cmd == cmdLoginResp
	})
	if err != nil {
		return 0, 0, err
	}
	if env.Code != 0 {
		return 0, 0, fmt.Errorf("login code=%d msg=%s", env.Code, env.Message)
	}
	var resp struct {
		UID int64 `json:"uid"`
	}
	_ = json.Unmarshal(env.Payload, &resp)
	return resp.UID, time.Since(start), nil
}

func runWSKeepalive(ctx context.Context, wsURL string, bots int, ramp, hbInterval time.Duration) {
	var (
		wg         sync.WaitGroup
		connected  atomic.Int64
		peakOnline atomic.Int64
		dialErrors atomic.Int64
		hbErrors   atomic.Int64
		loginLat   latencyRecorder
		hbLat      latencyRecorder
		connectLat latencyRecorder
	)

	startAll := time.Now()
	stepDelay := time.Duration(0)
	if bots > 1 && ramp > 0 {
		stepDelay = ramp / time.Duration(bots)
	}

	for i := 0; i < bots; i++ {
		if ctx.Err() != nil {
			break
		}
		if stepDelay > 0 && i > 0 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(stepDelay):
			}
		}
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			t0 := time.Now()
			cli, err := dialWS(ctx, wsURL)
			if err != nil {
				dialErrors.Add(1)
				return
			}
			connectLat.Record(time.Since(t0))
			defer cli.Close()

			_, ldur, err := cli.LoginGuest(fmt.Sprintf("LT_WS_%d", id))
			if err != nil {
				dialErrors.Add(1)
				return
			}
			loginLat.Record(ldur)

			cur := connected.Add(1)
			for {
				p := peakOnline.Load()
				if cur <= p || peakOnline.CompareAndSwap(p, cur) {
					break
				}
			}
			defer connected.Add(-1)

			ticker := time.NewTicker(hbInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					tPing := time.Now()
					seq, err := cli.Send(cmdHeartbeatReq, map[string]any{})
					if err != nil {
						hbErrors.Add(1)
						return
					}
					_, err = cli.ReadUntil(time.Now().Add(5*time.Second), func(e *envelope) bool {
						return e.Cmd == cmdHeartbeatResp && (e.Seq == seq || e.Seq == 0)
					})
					if err != nil {
						if ctx.Err() == nil {
							hbErrors.Add(1)
						}
						return
					}
					hbLat.Record(time.Since(tPing))
				}
			}
		}(i)
	}

	<-ctx.Done()
	wg.Wait()
	elapsed := time.Since(startAll)

	fmt.Println("=== LOADTEST RESULT [mode=ws] ===")
	fmt.Printf("  target=%s bots=%d elapsed=%s peak_online=%d dial_err=%d hb_err=%d\n",
		wsURL, bots, elapsed.Round(time.Millisecond), peakOnline.Load(), dialErrors.Load(), hbErrors.Load())
	fmt.Println(connectLat.Summary("ws_connect", elapsed))
	fmt.Println(loginLat.Summary("guest_login", elapsed))
	fmt.Println(hbLat.Summary("heartbeat_rtt", elapsed))
}

// 揭棋开局 100% 合法走法（红黑双方各 5 个暗兵向前走 1 步，互不冲突且不露将）。
var (
	redOpeningMoves = [][2]pos{
		{{6, 0}, {5, 0}},
		{{6, 2}, {5, 2}},
		{{6, 4}, {5, 4}},
		{{6, 6}, {5, 6}},
		{{6, 8}, {5, 8}},
	}
	blackOpeningMoves = [][2]pos{
		{{3, 0}, {4, 0}},
		{{3, 2}, {4, 2}},
		{{3, 4}, {4, 4}},
		{{3, 6}, {4, 6}},
		{{3, 8}, {4, 8}},
	}
)

func runPVP(ctx context.Context, wsURL string, bots int, ramp, moveThink time.Duration) {
	pairs := bots / 2
	if pairs < 1 {
		pairs = 1
	}

	var (
		wg          sync.WaitGroup
		roomsDone   atomic.Int64
		movesOK     atomic.Int64
		errorsTotal atomic.Int64
		loginLat    latencyRecorder
		createLat   latencyRecorder
		moveLat     latencyRecorder
		resignLat   latencyRecorder
	)

	startAll := time.Now()
	stepDelay := time.Duration(0)
	if pairs > 1 && ramp > 0 {
		stepDelay = ramp / time.Duration(pairs)
	}

	for p := 0; p < pairs; p++ {
		if ctx.Err() != nil {
			break
		}
		if stepDelay > 0 && p > 0 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(stepDelay):
			}
		}
		wg.Add(1)
		go func(pairID int) {
			defer wg.Done()
			red, err := dialWS(ctx, wsURL)
			if err != nil {
				errorsTotal.Add(1)
				return
			}
			defer red.Close()
			black, err := dialWS(ctx, wsURL)
			if err != nil {
				errorsTotal.Add(1)
				return
			}
			defer black.Close()

			_, d1, err := red.LoginGuest(fmt.Sprintf("LT_R_%d", pairID))
			if err != nil {
				errorsTotal.Add(1)
				return
			}
			loginLat.Record(d1)
			_, d2, err := black.LoginGuest(fmt.Sprintf("LT_B_%d", pairID))
			if err != nil {
				errorsTotal.Add(1)
				return
			}
			loginLat.Record(d2)

			for ctx.Err() == nil {
				// 1. 红方建房（RequireReady=false，黑方加入即自动开局）
				tCreate := time.Now()
				if _, err := red.Send(cmdRoomCreateReq, map[string]any{
					"mode":          1,
					"require_ready": false,
				}); err != nil {
					errorsTotal.Add(1)
					return
				}
				snapEnv, err := red.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
					return e.Cmd == cmdRoomSnapshotNotify
				})
				if err != nil || snapEnv.Code != 0 {
					if ctx.Err() == nil {
						errorsTotal.Add(1)
					}
					return
				}
				var snap struct {
					RoomID string `json:"room_id"`
				}
				_ = json.Unmarshal(snapEnv.Payload, &snap)
				if snap.RoomID == "" {
					errorsTotal.Add(1)
					return
				}
				createLat.Record(time.Since(tCreate))

				// 2. 黑方加入房间
				if _, err := black.Send(cmdRoomJoinReq, map[string]any{"room_id": snap.RoomID}); err != nil {
					errorsTotal.Add(1)
					return
				}
				if _, err := black.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
					return e.Cmd == cmdRoomSnapshotNotify
				}); err != nil {
					if ctx.Err() == nil {
						errorsTotal.Add(1)
					}
					return
				}

				// 3. 轮流执行 10 步合法揭棋走子（红5 + 黑5）
				gameFailed := false
				for step := 0; step < 5 && ctx.Err() == nil; step++ {
					// Red move
					if moveThink > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(moveThink):
						}
					}
					tMove := time.Now()
					if _, err := red.Send(cmdMoveReq, map[string]any{
						"room_id": snap.RoomID,
						"from":    redOpeningMoves[step][0],
						"to":      redOpeningMoves[step][1],
					}); err != nil {
						errorsTotal.Add(1)
						return
					}
					mvEnv, err := red.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
						return e.Cmd == cmdMoveBroadcast
					})
					if err != nil || mvEnv.Code != 0 {
						if ctx.Err() == nil {
							errorsTotal.Add(1)
						}
						gameFailed = true
						break
					}
					moveLat.Record(time.Since(tMove))
					movesOK.Add(1)

					// Drain Black's broadcast so Black knows it's its turn
					if _, err := black.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
						return e.Cmd == cmdMoveBroadcast
					}); err != nil {
						if ctx.Err() == nil {
							errorsTotal.Add(1)
						}
						gameFailed = true
						break
					}

					// Black move
					if moveThink > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(moveThink):
						}
					}
					tMove = time.Now()
					if _, err := black.Send(cmdMoveReq, map[string]any{
						"room_id": snap.RoomID,
						"from":    blackOpeningMoves[step][0],
						"to":      blackOpeningMoves[step][1],
					}); err != nil {
						errorsTotal.Add(1)
						return
					}
					mvEnv, err = black.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
						return e.Cmd == cmdMoveBroadcast
					})
					if err != nil || mvEnv.Code != 0 {
						if ctx.Err() == nil {
							errorsTotal.Add(1)
						}
						gameFailed = true
						break
					}
					moveLat.Record(time.Since(tMove))
					movesOK.Add(1)

					if _, err := red.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
						return e.Cmd == cmdMoveBroadcast
					}); err != nil {
						if ctx.Err() == nil {
							errorsTotal.Add(1)
						}
						gameFailed = true
						break
					}
				}
				if gameFailed || ctx.Err() != nil {
					break
				}

				// 4. 穿插一次房间聊天
				_, _ = red.Send(cmdChatSendReq, map[string]any{
					"channel": 2,
					"room_id": snap.RoomID,
					"content": "gg",
				})

				// 5. 红方认输触发结算与复盘落盘，双方退房开始下一局
				tResign := time.Now()
				if _, err := red.Send(cmdResignReq, map[string]any{"room_id": snap.RoomID}); err != nil {
					errorsTotal.Add(1)
					return
				}
				if _, err := red.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
					return e.Cmd == cmdGameOverNotify
				}); err != nil {
					if ctx.Err() == nil {
						errorsTotal.Add(1)
					}
					return
				}
				resignLat.Record(time.Since(tResign))
				_, _ = black.ReadUntil(time.Now().Add(5*time.Second), func(e *envelope) bool {
					return e.Cmd == cmdGameOverNotify
				})
				_, _ = red.Send(cmdLeaveRoomReq, map[string]any{"room_id": snap.RoomID})
				_, _ = black.Send(cmdLeaveRoomReq, map[string]any{"room_id": snap.RoomID})
				roomsDone.Add(1)
			}
		}(p)
	}

	<-ctx.Done()
	wg.Wait()
	elapsed := time.Since(startAll)

	fmt.Println("=== LOADTEST RESULT [mode=pvp] ===")
	fmt.Printf("  target=%s bots=%d pairs=%d elapsed=%s rooms_completed=%d moves_ok=%d errors=%d\n",
		wsURL, pairs*2, pairs, elapsed.Round(time.Millisecond), roomsDone.Load(), movesOK.Load(), errorsTotal.Load())
	fmt.Println(loginLat.Summary("guest_login", elapsed))
	fmt.Println(createLat.Summary("create_room", elapsed))
	fmt.Println(moveLat.Summary("move_rtt", elapsed))
	fmt.Println(resignLat.Summary("resign_settle", elapsed))
}

func runAIHint(ctx context.Context, wsURL string, bots int, difficulty int) {
	var (
		wg          sync.WaitGroup
		hintsOK     atomic.Int64
		errorsTotal atomic.Int64
		hintLat     latencyRecorder
	)
	startAll := time.Now()

	for i := 0; i < bots; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			cli, err := dialWS(ctx, wsURL)
			if err != nil {
				errorsTotal.Add(1)
				return
			}
			defer cli.Close()

			if _, _, err := cli.LoginGuest(fmt.Sprintf("LT_AI_%d", id)); err != nil {
				errorsTotal.Add(1)
				return
			}
			// 发起人机对局 (MatchTypePvEAI = 2)
			if _, err := cli.Send(cmdMatchStartReq, map[string]any{
				"mode":           1,
				"match_type":     2,
				"ai_difficulty":  difficulty,
				"preferred_side": 1, // Red
			}); err != nil {
				errorsTotal.Add(1)
				return
			}
			mfEnv, err := cli.ReadUntil(time.Now().Add(10*time.Second), func(e *envelope) bool {
				return e.Cmd == cmdMatchFoundNotify
			})
			if err != nil || mfEnv.Code != 0 {
				errorsTotal.Add(1)
				return
			}
			var mf struct {
				RoomID string `json:"room_id"`
			}
			_ = json.Unmarshal(mfEnv.Payload, &mf)

			// 连续请求 AI Hint，观测 PikaJieQi 单进程队列延迟
			for ctx.Err() == nil {
				t0 := time.Now()
				if _, err := cli.Send(cmdHintReq, map[string]any{"room_id": mf.RoomID}); err != nil {
					errorsTotal.Add(1)
					return
				}
				resp, err := cli.ReadUntil(time.Now().Add(30*time.Second), func(e *envelope) bool {
					return e.Cmd == cmdHintResp
				})
				if err != nil || resp.Code != 0 {
					if ctx.Err() == nil {
						errorsTotal.Add(1)
					}
					return
				}
				hintLat.Record(time.Since(t0))
				hintsOK.Add(1)
			}
		}(i)
	}

	<-ctx.Done()
	wg.Wait()
	elapsed := time.Since(startAll)

	fmt.Println("=== LOADTEST RESULT [mode=ai] ===")
	fmt.Printf("  target=%s bots=%d difficulty=%d elapsed=%s hints_ok=%d errors=%d\n",
		wsURL, bots, difficulty, elapsed.Round(time.Millisecond), hintsOK.Load(), errorsTotal.Load())
	fmt.Println(hintLat.Summary("ai_hint_rtt", elapsed))
}

func main() {
	wsURL := flag.String("url", "ws://127.0.0.1:8080/ws", "gateway websocket endpoint")
	mode := flag.String("mode", "pvp", "load test mode: ws | pvp | ai")
	bots := flag.Int("bots", 100, "number of concurrent virtual players")
	duration := flag.Duration("duration", 30*time.Second, "load test duration")
	ramp := flag.Duration("ramp", 5*time.Second, "ramp-up duration")
	hbInterval := flag.Duration("hb", 5*time.Second, "heartbeat interval for mode=ws")
	think := flag.Duration("think", 20*time.Millisecond, "per-move think delay for mode=pvp")
	difficulty := flag.Int("difficulty", 1, "AI difficulty (1=easy,2=medium,3=hard,4=master) for mode=ai")
	flag.Parse()

	if _, err := url.Parse(*wsURL); err != nil {
		log.Fatalf("invalid url: %v", err)
	}

	log.Printf("[loadtest] start mode=%s target=%s bots=%d duration=%s ramp=%s", *mode, *wsURL, *bots, *duration, *ramp)
	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()

	switch *mode {
	case "ws":
		runWSKeepalive(ctx, *wsURL, *bots, *ramp, *hbInterval)
	case "pvp":
		runPVP(ctx, *wsURL, *bots, *ramp, *think)
	case "ai":
		runAIHint(ctx, *wsURL, *bots, *difficulty)
	default:
		log.Fatalf("unknown mode: %s (expected ws|pvp|ai)", *mode)
	}
}
