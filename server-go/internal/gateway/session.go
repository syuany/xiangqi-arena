package gateway

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// wsSession 封装单个 gorilla/websocket 连接，采用单写协程 (writePump) 确保零并发写冲突。
type wsSession struct {
	conn      *websocket.Conn
	sendCh    chan []byte
	doneCh    chan struct{}
	closeOne  sync.Once
	clientIP  string
	userAgent string

	metaMu   sync.RWMutex
	uid      int64
	nickname string
}

func newWSSession(conn *websocket.Conn, clientIP, userAgent string) *wsSession {
	return &wsSession{
		conn:      conn,
		sendCh:    make(chan []byte, 64),
		doneCh:    make(chan struct{}),
		clientIP:  clientIP,
		userAgent: userAgent,
	}
}

func (s *wsSession) ClientIP() string {
	return s.clientIP
}

func (s *wsSession) UserAgent() string {
	return s.userAgent
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx >= 0 {
			xff = xff[:idx]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *wsSession) UID() int64 {
	s.metaMu.RLock()
	defer s.metaMu.RUnlock()
	return s.uid
}

func (s *wsSession) Nickname() string {
	s.metaMu.RLock()
	defer s.metaMu.RUnlock()
	return s.nickname
}

func (s *wsSession) SetIdentity(uid int64, nickname string) {
	s.metaMu.Lock()
	s.uid = uid
	s.nickname = nickname
	s.metaMu.Unlock()
}

func (s *wsSession) Send(frame []byte) error {
	select {
	case <-s.doneCh:
		return ErrSessionClosed
	default:
	}
	select {
	case s.sendCh <- frame:
		return nil
	case <-s.doneCh:
		return ErrSessionClosed
	default:
		return ErrSendQueueFull
	}
}

func (s *wsSession) KickOut(reason string) error {
	frame, err := MarshalEnvelope(CmdKickOutNotify, 0, ErrDuplicateLogin, reason, KickOutNotify{Reason: reason})
	if err != nil {
		return err
	}
	_ = s.Send(frame)
	// 给 writePump 短暂时间刷出 KickOut 帧。
	time.Sleep(15 * time.Millisecond)
	return nil
}

func (s *wsSession) Close() error {
	var err error
	s.closeOne.Do(func() {
		close(s.doneCh)
		err = s.conn.Close()
	})
	return err
}

func (s *wsSession) writePump() {
	defer func() {
		_ = s.Close()
	}()
	for {
		select {
		case frame := <-s.sendCh:
			_ = s.conn.SetWriteDeadline(time.Now().Add(defaultWriteTimeout))
			if err := s.conn.WriteMessage(websocket.TextMessage, frame); err != nil {
				return
			}
		case <-s.doneCh:
			// 尽量排空已在队列中的最后一帧（如 KickOutNotify）。
			for {
				select {
				case frame := <-s.sendCh:
					_ = s.conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
					_ = s.conn.WriteMessage(websocket.TextMessage, frame)
				default:
					return
				}
			}
		}
	}
}
