package app

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"golang.org/x/term"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// Подкоманды администратора:
//
//	app admin create-user -login LOGIN -name NAME [-email EMAIL]
//	app admin reset-password -login LOGIN
//
// Пароль читается с терминала без эха (с повторным вводом), а если stdin не
// терминал — одной строкой из stdin. Флагом, аргументом или переменной
// окружения пароль не передаётся и никуда не пишется. Команды поднимают
// конфиг и пул, но не HTTP и не миграции: схему создаёт app serve.

// AdminUsage — справка по подкомандам администратора.
const AdminUsage = `usage:
  app [-env FILE] admin create-user -login LOGIN -name NAME [-email EMAIL]
  app [-env FILE] admin reset-password -login LOGIN
the password is read from the terminal (no echo, asked twice) or as one line from stdin`

// errUsage — неверные аргументы подкоманды.
var errUsage = errors.New("invalid arguments")

// adminIO — откуда читать пароль и куда писать подсказки и итог.
type adminIO struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// isTerminal сообщает, что stdin — терминал (тогда пароль читается без эха).
	isTerminal func() bool
	// readHidden читает строку с терминала без эха.
	readHidden func() (string, error)
}

func osAdminIO() adminIO {
	fd := int(os.Stdin.Fd()) //nolint:gosec // дескриптор stdin всегда маленькое число
	return adminIO{
		stdin:      os.Stdin,
		stdout:     os.Stdout,
		stderr:     os.Stderr,
		isTerminal: func() bool { return term.IsTerminal(fd) },
		readHidden: func() (string, error) {
			b, err := term.ReadPassword(fd)
			return string(b), err
		},
	}
}

// adminCommand — разобранная подкоманда.
type adminCommand struct {
	name  string
	login string
	uname string
	email string
}

// parseAdminArgs разбирает `create-user …` или `reset-password …`.
func parseAdminArgs(args []string, stderr io.Writer) (adminCommand, error) {
	if len(args) == 0 {
		return adminCommand{}, errUsage
	}
	cmd := adminCommand{name: args[0]}
	fs := flag.NewFlagSet("admin "+cmd.name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cmd.login, "login", "", "user login")

	switch cmd.name {
	case "create-user":
		fs.StringVar(&cmd.uname, "name", "", "display name")
		fs.StringVar(&cmd.email, "email", "", "email (optional)")
	case "reset-password":
	default:
		return adminCommand{}, errUsage
	}

	if err := fs.Parse(args[1:]); err != nil {
		return adminCommand{}, errUsage
	}
	if fs.NArg() > 0 || cmd.login == "" || (cmd.name == "create-user" && cmd.uname == "") {
		return adminCommand{}, errUsage
	}
	return cmd, nil
}

// readPassword читает пароль: с терминала — без эха и дважды, иначе — первую
// строку stdin (без завершающего перевода строки).
func readPassword(aio adminIO) (string, error) {
	if aio.isTerminal() {
		_, _ = fmt.Fprint(aio.stderr, "Пароль: ")
		first, err := aio.readHidden()
		_, _ = fmt.Fprintln(aio.stderr)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		_, _ = fmt.Fprint(aio.stderr, "Повторите пароль: ")
		second, err := aio.readHidden()
		_, _ = fmt.Fprintln(aio.stderr)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		if first != second {
			return "", errors.New("passwords do not match")
		}
		return first, nil
	}

	line, err := bufio.NewReader(aio.stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errors.New("empty password on stdin")
	}
	return line, nil
}

// Admin выполняет подкоманду администратора. args — всё после слова admin.
func Admin(ctx context.Context, envFile string, args []string) error {
	return runAdmin(ctx, envFile, args, osAdminIO())
}

func runAdmin(ctx context.Context, envFile string, args []string, aio adminIO) error {
	cmd, err := parseAdminArgs(args, aio.stderr)
	if err != nil {
		_, _ = fmt.Fprintln(aio.stderr, AdminUsage)
		return err
	}

	cfg, err := config.Load(envFile)
	if err != nil {
		return err
	}
	logger.Init(logger.Config{
		Service: serviceName,
		Version: version,
		Env:     cfg.App.Env,
		Level:   "warn", // консольной команде хватает предупреждений
		Pretty:  !cfg.App.IsProd(),
	})

	pw, err := readPassword(aio)
	if err != nil {
		return err
	}

	pool, err := postgres.NewPool(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	ok, err := postgres.HasSchema(ctx, pool)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("database schema is missing: start the service once (app serve) to apply migrations")
	}

	svc, err := newAuthService(pool, password.DefaultCost)
	if err != nil {
		return err
	}

	switch cmd.name {
	case "create-user":
		u, err := svc.CreateUser(ctx, cmd.login, cmd.uname, cmd.email, pw)
		if err != nil {
			return describeAdminError(err)
		}
		_, _ = fmt.Fprintf(aio.stdout, "Пользователь %s (id %d) создан.\n", u.Login, u.ID)
	case "reset-password":
		u, err := svc.ResetPassword(ctx, cmd.login, pw)
		if err != nil {
			return describeAdminError(err)
		}
		_, _ = fmt.Fprintf(aio.stdout, "Пароль пользователя %s изменён, все его сессии закрыты.\n", u.Login)
	}
	return nil
}

// fieldProblems — расшифровка ошибок полей для консоли.
var fieldProblems = map[error]string{
	field.ErrRequired:      "required",
	field.ErrTooShort:      "too short",
	field.ErrTooLong:       "too long",
	field.ErrInvalidFormat: "invalid format",
	field.ErrInvalid:       "invalid",
}

// describeAdminError делает ошибку сценария понятной в консоли. Значения
// полей (и тем более пароль) в текст не попадают.
func describeAdminError(err error) error {
	var ve *user.ValidationError
	switch {
	case errors.As(err, &ve):
		parts := make([]string, 0, len(ve.Fields))
		for name, ferr := range ve.Fields {
			problem := "invalid"
			for known, text := range fieldProblems {
				if errors.Is(ferr, known) {
					problem = text
				}
			}
			parts = append(parts, name+": "+problem)
		}
		sort.Strings(parts)
		return fmt.Errorf("invalid fields: %s (login: 3-32 of a-z 0-9 _; name: 1-64; password: 8+ chars, at most 72 bytes)",
			strings.Join(parts, ", "))
	case errors.Is(err, user.ErrLoginTaken):
		return errors.New("login is already taken")
	case errors.Is(err, user.ErrNotFound):
		return errors.New("user with this login not found")
	}
	return err
}
