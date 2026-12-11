package converter

import (
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// CallSummary — сводка звонка для участников чата.
func CallSummary(s call.Summary) dto.CallSummary {
	participants := make([]dto.CallParticipant, 0, len(s.Participants))
	for _, p := range s.Participants {
		participants = append(participants, CallParticipant(p))
	}
	return dto.CallSummary{
		CallId:       openapi_types.UUID(s.CallID),
		ChatId:       s.ChatID,
		Kind:         CallKind(s.Kind),
		Count:        len(participants),
		Capacity:     call.Capacity,
		Participants: participants,
		StartedAt:    s.StartedAt,
	}
}

// CallParticipant — краткие сведения об участнике звонка.
func CallParticipant(p call.Participant) dto.CallParticipant {
	return dto.CallParticipant{
		PeerId:  string(p.PeerID),
		UserId:  optionalUserID(p.UserID, p.IsGuest),
		Name:    p.Name,
		IsGuest: p.IsGuest,
	}
}

// CallPeer — участник звонка с состоянием микрофона и связи.
func CallPeer(p call.Peer) dto.CallPeer {
	return dto.CallPeer{
		PeerId:       string(p.ID),
		UserId:       optionalUserID(p.UserID, p.IsGuest),
		IsGuest:      p.IsGuest,
		Name:         p.Name,
		Muted:        p.Muted,
		MicAvailable: p.MicAvailable,
		Reconnecting: p.Reconnecting,
		JoinedAt:     p.JoinedAt,
	}
}

// CallPeers переводит список участников.
func CallPeers(ps []call.Peer) []dto.CallPeer {
	out := make([]dto.CallPeer, 0, len(ps))
	for _, p := range ps {
		out = append(out, CallPeer(p))
	}
	return out
}

// CallKind переводит вид звонка.
func CallKind(k call.Kind) dto.CallKind {
	if k == call.KindDirect {
		return dto.CallKindDirect
	}
	return dto.CallKindGroup
}

// GuestLink — гостевая ссылка с полным адресом страницы гостя.
// publicURL — PUBLIC_URL сервиса (без завершающего «/» или с ним).
func GuestLink(l call.GuestLink, publicURL string) dto.GuestLink {
	return dto.GuestLink{
		Token: l.Token,
		Url:   strings.TrimRight(publicURL, "/") + "/g/" + l.Token,
	}
}

// optionalUserID — id пользователя или null у гостя.
func optionalUserID(userID int64, isGuest bool) *int64 {
	if isGuest || userID == 0 {
		return nil
	}
	id := userID
	return &id
}
