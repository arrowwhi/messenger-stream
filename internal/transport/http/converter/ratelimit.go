package converter

import (
	"fmt"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// RetryAfterSeconds переводит паузу в целые секунды для Retry-After и
// retry_after: с округлением вверх и не меньше 1 (схема RetryAfter: minimum 1).
func RetryAfterSeconds(d time.Duration) int {
	secs := int((d + time.Second - 1) / time.Second)
	return max(secs, 1)
}

// RateLimited — тело ответа 429 rate_limited с retry_after; secs — результат
// RetryAfterSeconds. Текст называет паузу в секундах, а от минуты — в
// минутах с округлением вверх.
func RateLimited(secs int) dto.Error {
	var msg string
	if secs < 60 {
		msg = fmt.Sprintf("Слишком много попыток. Попробуйте через %d сек.", secs)
	} else {
		msg = fmt.Sprintf("Слишком много попыток. Попробуйте через %d мин.", (secs+59)/60)
	}
	body := Error(dto.ErrorCodeRateLimited, msg, nil)
	body.Error.RetryAfter = &secs
	return body
}
