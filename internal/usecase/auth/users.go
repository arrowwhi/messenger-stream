package auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// MaxUserIDs — сколько профилей можно запросить по ids за раз (как в контракте).
const MaxUserIDs = 100

// UserPage — страница пользователей. NextCursor пуст, если дальше ничего нет.
type UserPage struct {
	Items      []user.User
	NextCursor string
}

// Me возвращает профиль пользователя.
func (s *Service) Me(ctx context.Context, userID int64) (user.User, error) {
	u, err := s.users.ByID(ctx, userID)
	if err != nil {
		return user.User{}, fmt.Errorf("me: %w", err)
	}
	return u, nil
}

// ProfileInput — изменение профиля: nil — поле не меняется, пустой Email
// удаляет email.
type ProfileInput struct {
	Name  *string
	Email *string
}

// UpdateMe меняет только переданные поля профиля. Имя и email нормализуются и
// проверяются по правилам домена; ошибки — *user.ValidationError.
func (s *Service) UpdateMe(ctx context.Context, userID int64, in ProfileInput) (user.User, error) {
	var upd user.ProfileUpdate
	fields := map[string]error{}
	if in.Name != nil {
		name := user.NormalizeName(*in.Name)
		fields["name"] = user.ValidateName(name)
		upd.Name = &name
	}
	if in.Email != nil {
		email := strings.TrimSpace(*in.Email)
		fields["email"] = user.ValidateEmail(email)
		upd.Email = &email
	}
	if err := user.Fields(fields); err != nil {
		return user.User{}, err
	}
	if upd.Name == nil && upd.Email == nil {
		return s.Me(ctx, userID)
	}

	u, err := s.users.UpdateProfile(ctx, userID, upd)
	if err != nil {
		return user.User{}, fmt.Errorf("update me: %w", err)
	}
	return u, nil
}

// SearchUsers — страница пользователей, кроме текущего (me), по имени без
// учёта регистра; query — подстрока имени или логина. cursor — непрозрачный
// курсор из предыдущей страницы (ErrInvalidCursor, если испорчен).
func (s *Service) SearchUsers(ctx context.Context, me int64, query string, limit int, cur string) (UserPage, error) {
	c, ok, err := decodeCursor(cur, cursorUsers)
	if err != nil {
		return UserPage{}, err
	}
	limit = pageLimit(limit)

	search := user.UserSearch{
		ExcludeID: me,
		Query:     strings.TrimSpace(query),
		Limit:     limit + 1, // лишняя строка — признак следующей страницы
	}
	if ok {
		search.After = &user.UserKey{Name: c.Name, ID: c.ID}
	}

	items, err := s.users.Search(ctx, search)
	if err != nil {
		return UserPage{}, fmt.Errorf("search users: %w", err)
	}

	page := UserPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(cursor{Kind: cursorUsers, Name: last.Name, ID: last.ID})
	}
	return page, nil
}

// UsersByIDs возвращает профили в порядке ids (повторы убираются,
// несуществующие пропускаются).
func (s *Service) UsersByIDs(ctx context.Context, ids []int64) ([]user.User, error) {
	seen := make(map[int64]struct{}, len(ids))
	uniq := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup || id <= 0 {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return []user.User{}, nil
	}

	users, err := s.users.ByIDs(ctx, uniq)
	if err != nil {
		return nil, fmt.Errorf("users by ids: %w", err)
	}
	return users, nil
}
