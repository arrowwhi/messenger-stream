package call

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/ports.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/call Store,ChatReader,MemberReader,UserReader

// peerIDBytes — случайных байт в peer_id: 16 байт дают 22 символа base64url,
// что укладывается в шаблон контракта ^[A-Za-z0-9_-]{16,64}$.
const peerIDBytes = 16

// Deps — зависимости сервиса. Now, Random и RingTimeout можно не задавать:
// по умолчанию time.Now, crypto/rand.Reader и call.RingTimeout.
type Deps struct {
	Rooms   call.Store
	Chats   call.ChatReader
	Members call.MemberReader
	Users   call.UserReader
	// Now — часы.
	Now func() time.Time
	// Random — источник случайных байт для call_id (UUID v4) и peer_id.
	Random io.Reader
	// RingTimeout — сколько звонит личный вызов до no_answer (в тестах —
	// короче).
	RingTimeout time.Duration
}

// Service — сценарии состояния звонков: вход и выход, гости, микрофон, показ
// экрана, чат звонка, обрыв и переподключение. Транспорта не знает: каждый
// метод возвращает снимок комнаты и доменные события для рассылки.
type Service struct {
	rooms   call.Store
	chats   call.ChatReader
	members call.MemberReader
	users   call.UserReader
	now     func() time.Time
	random  io.Reader
	ring    time.Duration
}

// NewService собирает сервис.
func NewService(d Deps) (*Service, error) {
	if d.Rooms == nil || d.Chats == nil || d.Members == nil || d.Users == nil {
		return nil, errors.New("call: rooms, chats, members and users are required")
	}
	s := &Service{
		rooms:   d.Rooms,
		chats:   d.Chats,
		members: d.Members,
		users:   d.Users,
		now:     d.Now,
		random:  d.Random,
		ring:    d.RingTimeout,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.random == nil {
		s.random = rand.Reader
	}
	if s.ring <= 0 {
		s.ring = call.RingTimeout
	}
	return s, nil
}

// JoinRequest — вход пользователя в звонок чата с соединения Conn.
type JoinRequest struct {
	ChatID, UserID int64
	Conn           call.ConnID
}

// GuestJoinRequest — вход гостя: CallID, PeerID и Name — из гостевой сессии.
type GuestJoinRequest struct {
	CallID call.ID
	PeerID call.PeerID
	Name   string
	Conn   call.ConnID
}

// Join — вход пользователя. Чат должен существовать, а пользователь — быть
// его участником (ошибки chat.ErrChatNotFound, chat.ErrNotMember и ошибки
// хранилищ пробрасываются как есть). Вид комнаты — по типу чата, название —
// название группы, имя участника — из профиля. Новое место получает новый
// peer_id; микрофон по умолчанию включён и доступен (клиент сразу присылает
// call.media со своим состоянием).
func (s *Service) Join(ctx context.Context, req JoinRequest) (call.JoinResult, error) {
	in, err := s.prepareJoin(ctx, req)
	if err != nil {
		return call.JoinResult{}, err
	}
	return s.rooms.Join(in)
}

// prepareJoin — часть Join до хранилища: проверки и чтения из базы, новые
// peer_id и call_id. Сигнализация выполняет её вне своей блокировки, а
// rooms.Join — под ней.
func (s *Service) prepareJoin(ctx context.Context, req JoinRequest) (call.JoinInput, error) {
	c, err := s.chats.Get(ctx, req.ChatID)
	if err != nil {
		return call.JoinInput{}, err
	}
	if _, err := s.members.Get(ctx, req.ChatID, req.UserID); err != nil {
		return call.JoinInput{}, err
	}
	u, err := s.users.ByID(ctx, req.UserID)
	if err != nil {
		return call.JoinInput{}, err
	}
	peerID, err := s.newPeerID()
	if err != nil {
		return call.JoinInput{}, err
	}
	callID, err := s.newCallID()
	if err != nil {
		return call.JoinInput{}, err
	}
	in := call.JoinInput{
		ChatID: req.ChatID,
		Kind:   call.KindDirect,
		Peer: call.Peer{
			ID: peerID, ConnID: req.Conn, UserID: u.ID, Name: u.Name, MicAvailable: true,
		},
		Now:       s.now(),
		NewCallID: callID,
	}
	if c.Type == chat.TypeGroup {
		in.Kind = call.KindGroup
		in.Title = c.Title
	}
	return in, nil
}

// joinPrepared — вторая часть Join: только хранилище.
func (s *Service) joinPrepared(in call.JoinInput) (call.JoinResult, error) {
	return s.rooms.Join(in)
}

// JoinGuest — вход гостя в групповую комнату по данным гостевой сессии.
func (s *Service) JoinGuest(_ context.Context, req GuestJoinRequest) (call.JoinResult, error) {
	p := call.Peer{ID: req.PeerID, ConnID: req.Conn, IsGuest: true, Name: req.Name, MicAvailable: true}
	return s.rooms.JoinGuest(req.CallID, p, s.now())
}

// Leave — выход из звонка (call.leave).
func (s *Service) Leave(_ context.Context, conn call.ConnID, callID call.ID) (call.Result, error) {
	return s.rooms.Leave(conn, callID, s.now())
}

// SetMedia — состояние микрофона (call.media).
func (s *Service) SetMedia(_ context.Context, conn call.ConnID, callID call.ID, muted, micAvailable bool) (call.Result, error) {
	return s.rooms.SetMedia(conn, callID, muted, micAvailable)
}

// StartScreen — начало показа экрана.
func (s *Service) StartScreen(_ context.Context, conn call.ConnID, callID call.ID) (call.Result, error) {
	return s.rooms.StartScreen(conn, callID)
}

// StopScreen — конец показа экрана.
func (s *Service) StopScreen(_ context.Context, conn call.ConnID, callID call.ID) (call.Result, error) {
	return s.rooms.StopScreen(conn, callID)
}

// SendChat — сообщение в чат звонка; текст обрезает и проверяет хранилище.
func (s *Service) SendChat(
	_ context.Context, conn call.ConnID, callID call.ID, clientID call.ClientID, text string,
) (call.ChatResult, error) {
	return s.rooms.AppendChat(conn, callID, clientID, text, s.now())
}

// ConnectionLost — соединение оборвалось: место удерживается ReconnectGrace.
func (s *Service) ConnectionLost(_ context.Context, conn call.ConnID) call.Result {
	return s.rooms.ConnectionLost(conn, s.now())
}

// ExpireLost освобождает места, не вернувшиеся за ReconnectGrace. Вызывается
// периодически владельцем таймера (хабом).
func (s *Service) ExpireLost(_ context.Context) []call.Result {
	return s.rooms.ExpireLost(s.now())
}

// RemoveUser выводит пользователя из звонка чата (удалён из группы или вышел).
func (s *Service) RemoveUser(_ context.Context, chatID, userID int64) call.Result {
	return s.rooms.RemoveUser(chatID, userID, s.now())
}

// CloseAll закрывает все комнаты с причиной ended (остановка сервера).
func (s *Service) CloseAll(_ context.Context) []call.Result {
	return s.rooms.CloseAll(call.EndEnded, s.now())
}

// snapshotByChat — копия комнаты чата.
func (s *Service) snapshotByChat(chatID int64) (call.Snapshot, bool) {
	return s.rooms.SnapshotByChat(chatID)
}

// Snapshot — копия комнаты; нет — call.ErrCallNotFound.
func (s *Service) Snapshot(_ context.Context, callID call.ID) (call.Snapshot, error) {
	snap, ok := s.rooms.Snapshot(callID)
	if !ok {
		return call.Snapshot{}, call.ErrCallNotFound
	}
	return snap, nil
}

// ActiveCalls — сводки идущих звонков по чатам.
func (s *Service) ActiveCalls(_ context.Context, chatIDs []int64) []call.Summary {
	return s.rooms.Summaries(chatIDs)
}

// Seat — место соединения.
func (s *Service) Seat(_ context.Context, conn call.ConnID) (call.Seat, bool) {
	return s.rooms.Seat(conn)
}

// newPeerID — случайный peer_id (base64url без выравнивания).
func (s *Service) newPeerID() (call.PeerID, error) {
	b := make([]byte, peerIDBytes)
	if _, err := io.ReadFull(s.random, b); err != nil {
		return "", fmt.Errorf("peer id: %w", err)
	}
	return call.PeerID(base64.RawURLEncoding.EncodeToString(b)), nil
}

// newCallID — случайный UUID версии 4.
func (s *Service) newCallID() (call.ID, error) {
	var id call.ID
	if _, err := io.ReadFull(s.random, id[:]); err != nil {
		return call.ID{}, fmt.Errorf("call id: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return id, nil
}
