package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/store"
)

func openStore(ctx context.Context, getenv func(string) string) (*store.Store, *config.Config, func(), error) {
	cfg, err := config.Load(getenv)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return nil, nil, nil, err
	}
	closeDB := func() { _ = database.Close() }
	if err := prepareSchema(ctx, database, cfg.Database.AutoMigrate, slog.New(slog.DiscardHandler)); err != nil {
		closeDB()
		return nil, nil, nil, err
	}
	return store.New(database), cfg, closeDB, nil
}

// createAdmin is the way in when nobody can log in: it works before setup (and then also
// creates the default organization, like the setup page) and after it.
func createAdmin(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("createadmin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	email := fs.String("email", "", "email address to log in with")
	name := fs.String("name", "", "display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	addr := store.NormalizeEmail(*email)
	if a, err := mail.ParseAddress(addr); err != nil || a.Address != addr {
		return fmt.Errorf("--email: %q is not a valid email address", *email)
	}
	displayName := strings.TrimSpace(*name)
	if displayName == "" {
		return errors.New("--name is required")
	}

	st, cfg, closeDB, err := openStore(ctx, getenv)
	if err != nil {
		return err
	}
	defer closeDB()

	hash, err := newPasswordHash(stdin, stderr, cfg.Auth.PasswordMinLength)
	if err != nil {
		return err
	}
	nu := store.NewUser{Email: addr, Name: displayName, PasswordHash: hash, IsSuperuser: true}

	needsSetup, err := st.NeedsSetup(ctx)
	if err != nil {
		return err
	}
	if needsSetup {
		_, org, err := st.Setup(ctx, nu)
		if err == nil {
			_, err = fmt.Fprintf(stdout, "created admin %s and organization %q\n", addr, org.Name)
			return err
		}
		if !errors.Is(err, store.ErrAlreadySetUp) {
			return err
		}
	}
	if _, err := st.CreateUser(ctx, nu); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return fmt.Errorf("a user with email %s already exists; use `tracelet resetpassword %s`", addr, addr)
		}
		return err
	}
	_, err = fmt.Fprintf(stdout, "created admin %s\n", addr)
	return err
}

func resetPassword(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) error {
	if len(args) != 1 {
		return errors.New("usage: tracelet resetpassword EMAIL")
	}
	st, cfg, closeDB, err := openStore(ctx, getenv)
	if err != nil {
		return err
	}
	defer closeDB()

	u, err := st.UserByEmail(ctx, args[0])
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no user with email %s", store.NormalizeEmail(args[0]))
	}
	if err != nil {
		return err
	}
	hash, err := newPasswordHash(stdin, stderr, cfg.Auth.PasswordMinLength)
	if err != nil {
		return err
	}
	if err := st.ResetPassword(ctx, u.ID, hash); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "password updated for %s; existing sessions were signed out\n", u.Email)
	return err
}

// newPasswordHash prompts twice without echo on a terminal, and otherwise reads one line from
// stdin so scripts can pipe a password in. Flags would leak it into shell history and ps.
func newPasswordHash(stdin io.Reader, prompt io.Writer, minLength int) (string, error) {
	var password string
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) { //nolint:gosec // file descriptors fit in int
		first, err := readHidden(f, prompt, "New password: ")
		if err != nil {
			return "", err
		}
		second, err := readHidden(f, prompt, "Repeat password: ")
		if err != nil {
			return "", err
		}
		if first != second {
			return "", errors.New("passwords do not match")
		}
		password = first
	} else {
		if stdin == nil {
			return "", errors.New("no password given on stdin")
		}
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		password = strings.TrimRight(line, "\r\n")
	}
	if err := auth.ValidatePassword(password, minLength); err != nil {
		return "", fmt.Errorf("password %w", err)
	}
	return auth.DefaultPasswordParams.Hash(password)
}

func readHidden(f *os.File, prompt io.Writer, label string) (string, error) {
	_, _ = fmt.Fprint(prompt, label)
	b, err := term.ReadPassword(int(f.Fd())) //nolint:gosec // file descriptors fit in int
	_, _ = fmt.Fprintln(prompt)
	return string(b), err
}
