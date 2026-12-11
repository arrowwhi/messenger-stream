package guest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/ports.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/call GuestRooms,GuestTokenStore,ChatReader,MemberReader
//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/realtime.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/realtime Publisher

const (
	// DefaultTokenTTL — абсолютный срок токена гостя: звонок дольше суток —
	// исключение, а погасший токен лишь просит гостя войти заново.
	DefaultTokenTTL = 24 * time.Hour

	// linkTokenBytes — случайных байт в токене ссылки: 18 байт дают 24
	// символа base64url (шаблон контракта ^[A-Za-z0-9_-]{16,64}$).
	linkTokenBytes = 18
	// guestTokenBytes — случайных байт в токене гостя (43 символа base64url).
	guestTokenBytes = 32
	// peerIDBytes — случайных байт в peer_id гостя, как у мест пользователей
	// (usecase call): 22 символа base64url.
	peerIDBytes = 16

	// linkTokenMin, linkTokenMax — длина токена ссылки по контракту.
	linkTokenMin = 16
	linkTokenMax = 64
)

// ErrLinkNotFound — у идущего звонка нет гостевой ссылки (GET → 404 not_found).
var ErrLinkNotFound = errors.New("guest link not found")

// Link — гостевая ссылка с полным адресом страницы гостя.
type Link struct {
	Token string
	// URL — абсолютный адрес <PublicURL>/g/<token>.
	URL string
}

// Preview — что видит гость до входа.
type Preview struct {
	ChatTitle    string
	Participants []call.Participant
}

// Session — выданная гостю сессия: Token отдаётся гостю один раз и нигде не
// хранится.
type Session struct {
	Token  string
	Peer   call.Peer
	CallID call.ID
}

// Principal — гость с действующим токеном: его место (в комнате, если он уже
// вошёл, иначе — из сессии) и сводка его звонка.
type Principal struct {
	Peer call.Peer
	Call call.Summary
}

// Deps — зависимости сервиса. Now, Random и TokenTTL можно не задавать: по
// умолчанию time.Now, crypto/rand.Reader и DefaultTokenTTL.
type Deps struct {
	Rooms   call.GuestRooms
	Tokens  call.GuestTokenStore
	Chats   call.ChatReader
	Members call.MemberReader
	// Events — рассылка call.guest_link (хаб WebSocket).
	Events realtime.Publisher
	// PublicURL — абсолютный внешний адрес сервиса (http(s)://…) для полного
	// адреса ссылки; обязателен (config.HTTP.BaseURL).
	PublicURL string
	Now       func() time.Time
	Random    io.Reader
	TokenTTL  time.Duration
}

// Service — гостевые ссылки, страница входа гостя и выдача гостевых сессий.
type Service struct {
	rooms     call.GuestRooms
	tokens    call.GuestTokenStore
	chats     call.ChatReader
	members   call.MemberReader
	events    realtime.Publisher
	publicURL string
	now       func() time.Time
	random    io.Reader
	ttl       time.Duration

	// publishMu упорядочивает рассылку call.guest_link: «перечитать снимок и
	// поставить кадр в очереди» выполняется целиком, поэтому последний
	// поставленный кадр всегда соответствует текущей ссылке комнаты. Под ним
	// нет ввода-вывода: хранилище — память, Publisher только ставит кадр в
	// очереди соединений и не блокируется.
	publishMu sync.Mutex
}

// NewService собирает сервис.
func NewService(d Deps) (*Service, error) {
	if d.Rooms == nil || d.Tokens == nil || d.Chats == nil || d.Members == nil || d.Events == nil {
		return nil, errors.New("guest: rooms, tokens, chats, members and events are required")
	}
	if !strings.HasPrefix(d.PublicURL, "http://") && !strings.HasPrefix(d.PublicURL, "https://") {
		return nil, errors.New("guest: public url must be an absolute http(s) url")
	}
	s := &Service{
		rooms:     d.Rooms,
		tokens:    d.Tokens,
		chats:     d.Chats,
		members:   d.Members,
		events:    d.Events,
		publicURL: strings.TrimRight(d.PublicURL, "/"),
		now:       d.Now,
		random:    d.Random,
		ttl:       d.TokenTTL,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.random == nil {
		s.random = rand.Reader
	}
	if s.ttl <= 0 {
		s.ttl = DefaultTokenTTL
	}
	return s, nil
}

// GetLink — ссылка идущего звонка чата. Не участник или чата нет — ошибки
// chat.ErrNotMember / chat.ErrChatNotFound (неотличимо, 404); у пользователя
// нет места в звонке (или звонка нет) — call.ErrNotInCall; ссылки нет —
// ErrLinkNotFound.
func (s *Service) GetLink(ctx context.Context, chatID, userID int64) (Link, error) {
	if _, err := s.members.Get(ctx, chatID, userID); err != nil {
		return Link{}, err
	}
	snap, ok := s.rooms.SnapshotByChat(chatID)
	if !ok || !hasUser(snap, userID) {
		return Link{}, call.ErrNotInCall
	}
	if snap.GuestLink == nil {
		return Link{}, ErrLinkNotFound
	}
	return s.link(snap.GuestLink.Token), nil
}

// CreateLink создаёт ссылку комнаты (идемпотентно: есть — та же, created
// false). Ошибки доступа — как у GetLink; личный звонок — call.ErrGroupOnly.
// Новая ссылка рассылается пользователям в звонке (call.guest_link).
func (s *Service) CreateLink(ctx context.Context, chatID, userID int64) (link Link, created bool, err error) {
	if _, err := s.members.Get(ctx, chatID, userID); err != nil {
		return Link{}, false, err
	}
	token, err := s.randomString(linkTokenBytes)
	if err != nil {
		return Link{}, false, fmt.Errorf("guest link token: %w", err)
	}
	snap, created, err := s.rooms.CreateGuestLink(chatID, userID, call.GuestLink{
		Token: token, CreatedBy: userID, CreatedAt: s.now(),
	})
	if err != nil {
		return Link{}, false, err
	}
	if created {
		s.publishLink(ctx, snap.ID)
	}
	return s.link(snap.GuestLink.Token), created, nil
}

// RevokeLink отзывает ссылку (идемпотентно). Вошедшие гости остаются.
// Ошибки доступа — как у GetLink. Если ссылка была, пользователям в звонке
// уходит call.guest_link с null.
func (s *Service) RevokeLink(ctx context.Context, chatID, userID int64) error {
	if _, err := s.members.Get(ctx, chatID, userID); err != nil {
		return err
	}
	snap, revoked, err := s.rooms.RevokeGuestLink(chatID, userID)
	if err != nil {
		return err
	}
	if revoked {
		s.publishLink(ctx, snap.ID)
	}
	return nil
}

// Preview — сведения о звонке для страницы входа гостя. Ссылки нет, отозвана
// или звонок закончился — call.ErrGuestLinkInvalid.
func (s *Service) Preview(ctx context.Context, linkToken string) (Preview, error) {
	snap, err := s.roomByLink(linkToken)
	if err != nil {
		return Preview{}, err
	}
	c, err := s.chats.Get(ctx, snap.ChatID)
	if errors.Is(err, chat.ErrChatNotFound) {
		return Preview{}, call.ErrGuestLinkInvalid
	}
	if err != nil {
		return Preview{}, err
	}
	return Preview{ChatTitle: c.Title, Participants: snap.Summary().Participants}, nil
}

// CreateSession выдаёт гостю сессию на один звонок. Имя обрезается по краям и
// должно быть 1–32 символа (иначе ошибка поля name); ссылка недействительна —
// call.ErrGuestLinkInvalid; мест нет — call.ErrRoomFull (проверка
// предварительная: место занимается при call.join).
func (s *Service) CreateSession(_ context.Context, linkToken, name string) (Session, error) {
	name = call.NormalizeGuestName(name)
	if err := call.ValidateGuestName(name); err != nil {
		return Session{}, chat.FieldError("name", err)
	}
	snap, err := s.roomByLink(linkToken)
	if err != nil {
		return Session{}, err
	}
	if len(snap.Peers) >= call.Capacity {
		return Session{}, call.ErrRoomFull
	}
	token, err := s.randomString(guestTokenBytes)
	if err != nil {
		return Session{}, fmt.Errorf("guest token: %w", err)
	}
	peerID, err := s.randomString(peerIDBytes)
	if err != nil {
		return Session{}, fmt.Errorf("guest peer id: %w", err)
	}
	now := s.now()
	gs := call.GuestSession{
		TokenHash: hashToken(token),
		PeerID:    call.PeerID(peerID),
		Name:      name,
		CallID:    snap.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(s.ttl),
	}
	if err := s.tokens.Issue(gs); err != nil {
		return Session{}, err
	}
	return Session{Token: token, Peer: sessionPeer(gs), CallID: snap.ID}, nil
}

// roomByLink — действующая комната по токену ссылки.
func (s *Service) roomByLink(token string) (call.Snapshot, error) {
	if !validLinkToken(token) {
		return call.Snapshot{}, call.ErrGuestLinkInvalid
	}
	snap, ok := s.rooms.SnapshotByGuestLink(token)
	if !ok || snap.Kind != call.KindGroup || snap.State != call.StateActive {
		return call.Snapshot{}, call.ErrGuestLinkInvalid
	}
	return snap, nil
}

// publishLink рассылает текущую ссылку комнаты callID соединениям
// пользователей в звонке; гостям ссылка не видна. Снимок перечитывается под
// publishMu: при одновременных создании и отзыве кадры могут прийти в любом
// порядке, но последний из них несёт актуальную ссылку (или null). Комната
// закрылась — рассылать нечего (её конец сообщит call.ended).
func (s *Service) publishLink(ctx context.Context, callID call.ID) {
	s.publishMu.Lock()
	defer s.publishMu.Unlock()

	snap, ok := s.rooms.Snapshot(callID)
	if !ok {
		return
	}
	conns := make([]realtime.ConnID, 0, len(snap.Peers))
	for _, p := range snap.Peers {
		if !p.IsGuest && p.ConnID != "" {
			conns = append(conns, realtime.ConnID(p.ConnID))
		}
	}
	if len(conns) == 0 {
		return
	}
	s.events.ToConns(ctx, conns, call.GuestLinkChanged{CallID: snap.ID, Link: snap.GuestLink, BaseURL: s.publicURL})
}

func (s *Service) link(token string) Link {
	return Link{Token: token, URL: s.publicURL + "/g/" + token}
}

// randomString — n криптослучайных байт в base64url без выравнивания.
func (s *Service) randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(s.random, b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// SessionsDeps — зависимости Sessions; Now по умолчанию time.Now.
type SessionsDeps struct {
	Rooms  call.GuestRooms
	Tokens call.GuestTokenStore
	Now    func() time.Time
}

// Sessions — проверка и жизнь токенов гостей. Отделена от Service, потому
// что нужна хабу WebSocket при его создании, а Service рассылает события
// через уже созданный хаб.
type Sessions struct {
	rooms  call.GuestRooms
	tokens call.GuestTokenStore
	now    func() time.Time
}

// NewSessions собирает проверку токенов.
func NewSessions(d SessionsDeps) (*Sessions, error) {
	if d.Rooms == nil || d.Tokens == nil {
		return nil, errors.New("guest: rooms and tokens are required")
	}
	s := &Sessions{rooms: d.Rooms, tokens: d.Tokens, now: d.Now}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// AuthenticateGuest проверяет токен гостя: сессия есть, срок не вышел, звонок
// идёт. Иначе — user.ErrUnauthorized (REST 401, WS 4401); погасшая сессия
// заодно удаляется.
func (s *Sessions) AuthenticateGuest(_ context.Context, token string) (Principal, error) {
	if token == "" {
		return Principal{}, user.ErrUnauthorized
	}
	hash := hashToken(token)
	gs, ok := s.tokens.Lookup(hash)
	if !ok {
		return Principal{}, user.ErrUnauthorized
	}
	if !gs.ExpiresAt.After(s.now()) {
		s.tokens.Revoke(hash)
		return Principal{}, user.ErrUnauthorized
	}
	snap, ok := s.rooms.Snapshot(gs.CallID)
	if !ok || snap.State != call.StateActive {
		s.tokens.RevokeCall(gs.CallID)
		return Principal{}, user.ErrUnauthorized
	}
	peer := sessionPeer(gs)
	for _, p := range snap.Peers {
		if p.ID == gs.PeerID {
			peer = p
			break
		}
	}
	return Principal{Peer: peer, Call: snap.Summary()}, nil
}

// RevokeToken гасит токен гостя (например, гость сам вышел из звонка).
func (s *Sessions) RevokeToken(_ context.Context, token string) bool {
	return s.tokens.Revoke(hashToken(token))
}

// RevokePeer гасит токен гостя по его месту.
func (s *Sessions) RevokePeer(_ context.Context, peer call.PeerID) bool {
	return s.tokens.RevokePeer(peer)
}

// RevokeCall гасит все токены звонка (звонок закончился, call.CallEnded).
func (s *Sessions) RevokeCall(_ context.Context, callID call.ID) int {
	return s.tokens.RevokeCall(callID)
}

// Cleanup удаляет истёкшие токены и токены закрытых комнат; возвращает число
// удалённых. Вызывается периодически (internal/app).
func (s *Sessions) Cleanup(_ context.Context) int {
	n := s.tokens.DeleteExpired(s.now())
	for _, id := range s.tokens.CallIDs() {
		if snap, ok := s.rooms.Snapshot(id); !ok || snap.State != call.StateActive {
			n += s.tokens.RevokeCall(id)
		}
	}
	return n
}

// sessionPeer — место гостя до входа в комнату.
func sessionPeer(gs call.GuestSession) call.Peer {
	return call.Peer{
		ID:           gs.PeerID,
		IsGuest:      true,
		Name:         gs.Name,
		MicAvailable: true,
		JoinedAt:     gs.CreatedAt,
	}
}

func hashToken(token string) [32]byte { return sha256.Sum256([]byte(token)) }

func hasUser(snap call.Snapshot, userID int64) bool {
	for _, p := range snap.Peers {
		if !p.IsGuest && p.UserID == userID {
			return true
		}
	}
	return false
}

// validLinkToken — токен ссылки по шаблону контракта ^[A-Za-z0-9_-]{16,64}$.
func validLinkToken(token string) bool {
	if len(token) < linkTokenMin || len(token) > linkTokenMax {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}
