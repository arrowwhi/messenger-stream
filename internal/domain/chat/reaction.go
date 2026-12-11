package chat

import "time"

// Emoji — реакция из фиксированного набора.
type Emoji string

// Набор реакций (DESIGN.md, «Панель реакций»). У сердца обязателен селектор
// варианта U+FE0F — значения сравниваются побайтно.
const (
	EmojiThumbsUp   Emoji = "\U0001F44D" // 👍
	EmojiHeart      Emoji = "❤️"         // ❤️
	EmojiJoy        Emoji = "\U0001F602" // 😂
	EmojiAstonished Emoji = "\U0001F62E" // 😮
	EmojiCry        Emoji = "\U0001F622" // 😢
	EmojiFire       Emoji = "\U0001F525" // 🔥
)

// Emojis — допустимые реакции в порядке показа в панели.
var Emojis = []Emoji{EmojiThumbsUp, EmojiHeart, EmojiJoy, EmojiAstonished, EmojiCry, EmojiFire}

// Valid сообщает, что эмодзи из набора.
func (e Emoji) Valid() bool {
	for _, allowed := range Emojis {
		if e == allowed {
			return true
		}
	}
	return false
}

// Reaction — реакция пользователя на сообщение (одна на пользователя).
type Reaction struct {
	MessageID int64
	UserID    int64
	Emoji     Emoji
	CreatedAt time.Time
}

// ReactionGroup — реакции одного вида: кто поставил, в порядке постановки.
type ReactionGroup struct {
	Emoji   Emoji
	UserIDs []int64
}

// Has сообщает, что среди поставивших есть пользователь.
func (g ReactionGroup) Has(userID int64) bool {
	for _, id := range g.UserIDs {
		if id == userID {
			return true
		}
	}
	return false
}

// GroupReactions собирает реакции одного сообщения по видам. Порядок групп —
// по первой постановке вида, порядок пользователей — по времени постановки
// (при равном времени — как во входном срезе).
func GroupReactions(reactions []Reaction) []ReactionGroup {
	sorted := make([]Reaction, len(reactions))
	copy(sorted, reactions)
	// Сортировка вставками устойчива и достаточна: на сообщении единицы реакций.
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j].CreatedAt.Before(sorted[j-1].CreatedAt); j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}

	groups := make([]ReactionGroup, 0, len(Emojis))
	index := make(map[Emoji]int, len(Emojis))
	for _, r := range sorted {
		i, ok := index[r.Emoji]
		if !ok {
			i = len(groups)
			index[r.Emoji] = i
			groups = append(groups, ReactionGroup{Emoji: r.Emoji})
		}
		groups[i].UserIDs = append(groups[i].UserIDs, r.UserID)
	}
	return groups
}
