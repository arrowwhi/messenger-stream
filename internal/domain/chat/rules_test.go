package chat_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

func TestValidateText(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"Привет", nil},
		{" \n\t ", field.ErrRequired},
		{strings.Repeat("ё", 4000), nil},
		{strings.Repeat("ё", 4001), field.ErrTooLong},
	}
	for _, tt := range tests {
		if got := chat.ValidateText(chat.NormalizeText(tt.in)); !errors.Is(got, tt.want) {
			t.Errorf("ValidateText(len %d) = %v, want %v", len(tt.in), got, tt.want)
		}
	}
}

func TestValidateTitle(t *testing.T) {
	if err := chat.ValidateTitle(chat.NormalizeTitle("  Поход на выходных ")); err != nil {
		t.Errorf("valid title: %v", err)
	}
	if err := chat.ValidateTitle(chat.NormalizeTitle("   ")); !errors.Is(err, field.ErrRequired) {
		t.Errorf("blank title: %v, want ErrRequired", err)
	}
	if err := chat.ValidateTitle(strings.Repeat("а", 65)); !errors.Is(err, field.ErrTooLong) {
		t.Errorf("long title: %v, want ErrTooLong", err)
	}
}

func TestEmojiSet(t *testing.T) {
	for _, e := range []string{"👍", "❤️", "😂", "😮", "😢", "🔥"} {
		if err := chat.ValidateEmoji(chat.Emoji(e)); err != nil {
			t.Errorf("ValidateEmoji(%q) = %v, want nil", e, err)
		}
	}
	// Сердце без селектора варианта U+FE0F и эмодзи не из набора не принимаются.
	for _, e := range []string{"❤", "👎", "", "ok"} {
		if err := chat.ValidateEmoji(chat.Emoji(e)); !errors.Is(err, field.ErrInvalid) {
			t.Errorf("ValidateEmoji(%q) = %v, want ErrInvalid", e, err)
		}
	}
}

func TestDirectPair(t *testing.T) {
	lo, hi, err := chat.DirectPair(7, 3)
	if err != nil || lo != 3 || hi != 7 {
		t.Errorf("DirectPair(7, 3) = %d, %d, %v; want 3, 7, nil", lo, hi, err)
	}
	lo, hi, err = chat.DirectPair(3, 7)
	if err != nil || lo != 3 || hi != 7 {
		t.Errorf("DirectPair(3, 7) = %d, %d, %v; want 3, 7, nil", lo, hi, err)
	}
	if _, _, err := chat.DirectPair(5, 5); !errors.Is(err, chat.ErrSelfChat) {
		t.Errorf("DirectPair(5, 5) err = %v, want ErrSelfChat", err)
	}
}

func TestChatPeerAndVisibility(t *testing.T) {
	direct := chat.Chat{Type: chat.TypeDirect, OwnerID: 3, DirectUserLo: 3, DirectUserHi: 7}
	if got := direct.PeerOf(3); got != 7 {
		t.Errorf("PeerOf(3) = %d, want 7", got)
	}
	if got := direct.PeerOf(7); got != 3 {
		t.Errorf("PeerOf(7) = %d, want 3", got)
	}
	if got := direct.PeerOf(9); got != 0 {
		t.Errorf("PeerOf(stranger) = %d, want 0", got)
	}
	if !direct.VisibleTo(3) || direct.VisibleTo(7) {
		t.Error("empty direct chat must be visible only to its creator")
	}
	direct.LastMessageID = 100
	if !direct.VisibleTo(7) {
		t.Error("direct chat with messages must be visible to the peer")
	}
	group := chat.Chat{Type: chat.TypeGroup, OwnerID: 1}
	if !group.VisibleTo(2) || !group.IsGroup() || !group.IsOwner(1) || group.IsOwner(2) {
		t.Error("group visibility or ownership is wrong")
	}
	if group.PeerOf(1) != 0 {
		t.Error("group has no peer")
	}
}

func TestAdvanceReadPointer(t *testing.T) {
	if next, changed := chat.AdvanceReadPointer(10, 15); next != 15 || !changed {
		t.Errorf("advance 10→15 = %d, %v", next, changed)
	}
	if next, changed := chat.AdvanceReadPointer(10, 5); next != 10 || changed {
		t.Errorf("advance 10→5 = %d, %v; pointer must not go back", next, changed)
	}
	if next, changed := chat.AdvanceReadPointer(10, 10); next != 10 || changed {
		t.Errorf("advance 10→10 = %d, %v", next, changed)
	}
}

func TestIsReadByOthers(t *testing.T) {
	if !chat.IsReadByOthers(10, 10) || chat.IsReadByOthers(11, 10) {
		t.Error("message is read when its id <= others' max pointer")
	}
}

func TestGroupReactions(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	in := []chat.Reaction{
		{UserID: 3, Emoji: chat.EmojiFire, CreatedAt: t0.Add(3 * time.Second)},
		{UserID: 1, Emoji: chat.EmojiThumbsUp, CreatedAt: t0.Add(1 * time.Second)},
		{UserID: 2, Emoji: chat.EmojiFire, CreatedAt: t0.Add(2 * time.Second)},
		{UserID: 4, Emoji: chat.EmojiThumbsUp, CreatedAt: t0.Add(4 * time.Second)},
	}
	got := chat.GroupReactions(in)
	want := []chat.ReactionGroup{
		{Emoji: chat.EmojiThumbsUp, UserIDs: []int64{1, 4}},
		{Emoji: chat.EmojiFire, UserIDs: []int64{2, 3}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GroupReactions = %+v, want %+v", got, want)
	}
	if !got[1].Has(3) || got[1].Has(1) {
		t.Error("ReactionGroup.Has is wrong")
	}
	if got := chat.GroupReactions(nil); got == nil || len(got) != 0 {
		t.Errorf("GroupReactions(nil) = %#v, want empty non-nil slice", got)
	}
	// Входной срез не меняется.
	if in[0].UserID != 3 {
		t.Error("GroupReactions must not reorder its input")
	}
}

func TestClientID(t *testing.T) {
	var zero chat.ClientID
	if !zero.IsZero() {
		t.Error("zero ClientID must report IsZero")
	}
	id := chat.ClientID{0x3f, 0x0c, 0x1a, 0x52, 0x6a, 0x1e, 0x4c, 0x47, 0x9a, 0x3e, 0x5b, 0x1d, 0x1f, 0x0b, 0x9a, 0x11}
	if got, want := id.String(), "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11"; got != want {
		t.Errorf("ClientID.String() = %q, want %q", got, want)
	}
}
