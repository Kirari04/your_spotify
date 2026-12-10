package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Kirari04/your_spotify/internal/application"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func resetPasswordCommand(dataDirectory *string) *cobra.Command {
	var username string
	command := &cobra.Command{
		Use:   "reset-password",
		Short: "Set a new local sign-in password for an account",
		Long: "Pick an account and set a new password for username and password sign-in. " +
			"The account is signed out everywhere and its reset links stop working. " +
			"Its role and Spotify connection stay the same. Stop the server first: " +
			"this command needs the data directory's application lock and does not contact Spotify.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return errors.New("reset-password needs an interactive terminal; with Docker, use docker compose run --rm app reset-password")
			}
			ctx := cmd.Context()
			path := filepath.Join(*dataDirectory, application.DatabaseName)
			if _, err := os.Stat(path); err != nil {
				return fmt.Errorf("no database at %s: %w", path, err)
			}
			release, err := storage.LockApplication(ctx, path)
			if err != nil {
				return fmt.Errorf("%w (stop the running server first)", err)
			}
			defer release()
			db, err := storage.Open(ctx, path)
			if err != nil {
				return err
			}
			defer db.Close()
			prompt := &terminalPrompt{in: bufio.NewReader(os.Stdin), out: cmd.OutOrStdout(), fd: int(os.Stdin.Fd())}
			return resetPassword(ctx, localauth.New(db), prompt, cmd.OutOrStdout(), username)
		},
	}
	command.Flags().StringVar(&username, "username", "", "Select the account with this local username instead of searching")
	return command
}

type prompter interface {
	Line(prompt string) (string, error)
	Secret(prompt string) (string, error)
}

type terminalPrompt struct {
	in  *bufio.Reader
	out io.Writer
	fd  int
}

func (p *terminalPrompt) Line(prompt string) (string, error) {
	fmt.Fprint(p.out, prompt)
	line, err := p.in.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (p *terminalPrompt) Secret(prompt string) (string, error) {
	fmt.Fprint(p.out, prompt)
	secret, err := term.ReadPassword(p.fd)
	fmt.Fprintln(p.out)
	return string(secret), err
}

const maxPromptAttempts = 3

// resetPassword runs the interactive reset: pick an account, confirm it,
// choose a username if it has none, and enter the new password twice.
func resetPassword(ctx context.Context, auth *localauth.Service, prompt prompter, out io.Writer, username string) error {
	accounts, err := auth.Accounts(ctx)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return errors.New("this instance has no accounts yet; the first account is created by signing in with Spotify")
	}
	var account localauth.Account
	if username != "" {
		account, err = accountByUsername(accounts, username)
	} else {
		account, err = pickAccount(prompt, out, accounts)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nAccount: %s\n", describe(account, true))
	answer, err := prompt.Line("Set a new password and sign this account out everywhere? [y/N] ")
	if err != nil {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errors.New("canceled; nothing was changed")
	}
	newUsername := ""
	if account.Username == "" {
		if newUsername, err = chooseUsername(ctx, auth, prompt, out, account); err != nil {
			return err
		}
	}
	password, err := choosePassword(prompt, out)
	if err != nil {
		return err
	}
	saved, err := auth.OperatorReset(ctx, account.ID, newUsername, password)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Password changed. %s can now sign in with the username %q.\n", printable(account.DisplayName), saved)
	fmt.Fprintln(out, "Existing sessions and reset links for this account were revoked.")
	return nil
}

func accountByUsername(accounts []localauth.Account, input string) (localauth.Account, error) {
	username, err := localauth.NormalizeUsername(input)
	if err != nil {
		return localauth.Account{}, err
	}
	for _, account := range accounts {
		if account.Username == username {
			return account, nil
		}
	}
	return localauth.Account{}, fmt.Errorf("no account uses the local username %q; run without --username to search", username)
}

func pickAccount(prompt prompter, out io.Writer, accounts []localauth.Account) (localauth.Account, error) {
	for {
		query, err := prompt.Line("Search accounts by display name or username (Enter lists all): ")
		if err != nil {
			return localauth.Account{}, err
		}
		matches := searchAccounts(accounts, query)
		if len(matches) == 0 {
			fmt.Fprintln(out, "No accounts match. Try another search.")
			continue
		}
		names := map[string]int{}
		for _, account := range matches {
			names[strings.ToLower(account.DisplayName)]++
		}
		for i, account := range matches {
			fmt.Fprintf(out, "%3d) %s\n", i+1, describe(account, names[strings.ToLower(account.DisplayName)] > 1))
		}
		choice, err := prompt.Line(fmt.Sprintf("Select an account [1-%d], or press Enter to search again: ", len(matches)))
		if err != nil {
			return localauth.Account{}, err
		}
		if strings.TrimSpace(choice) == "" {
			continue
		}
		index, err := strconv.Atoi(strings.TrimSpace(choice))
		if err != nil || index < 1 || index > len(matches) {
			fmt.Fprintln(out, "Enter one of the listed numbers.")
			continue
		}
		return matches[index-1], nil
	}
}

func searchAccounts(accounts []localauth.Account, query string) []localauth.Account {
	query = strings.ToLower(strings.TrimSpace(query))
	var matches []localauth.Account
	for _, account := range accounts {
		if query == "" || strings.Contains(strings.ToLower(account.DisplayName), query) ||
			(account.Username != "" && strings.Contains(account.Username, query)) {
			matches = append(matches, account)
		}
	}
	return matches
}

// describe shows an account on one line. Duplicate display names also show
// the Spotify username, which the operator can recognize.
func describe(account localauth.Account, details bool) string {
	parts := []string{printable(account.DisplayName)}
	if account.Username != "" {
		parts = append(parts, "username "+printable(account.Username))
	} else {
		parts = append(parts, "no local sign-in")
	}
	if account.Admin {
		parts = append(parts, "admin")
	} else {
		parts = append(parts, "member")
	}
	if details {
		parts = append(parts, "Spotify "+printable(account.SpotifyID))
	}
	return strings.Join(parts, " · ")
}

// printable drops control and formatting characters, such as terminal escape
// sequences and bidirectional overrides, from account fields that Spotify or
// users chose before they reach the operator's terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func chooseUsername(ctx context.Context, auth *localauth.Service, prompt prompter, out io.Writer, account localauth.Account) (string, error) {
	suggested, err := auth.Suggest(ctx, account.ID)
	if err != nil {
		return "", err
	}
	fmt.Fprintln(out, "This account has not used local sign-in yet. Choose its username.")
	accounts, err := auth.Accounts(ctx)
	if err != nil {
		return "", err
	}
	for range maxPromptAttempts {
		label := "Username: "
		if suggested != "" {
			label = fmt.Sprintf("Username [%s]: ", printable(suggested))
		}
		input, err := prompt.Line(label)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(input) == "" {
			input = suggested
		}
		username, err := localauth.NormalizeUsername(input)
		if err != nil {
			fmt.Fprintf(out, "%s.\n", err)
			continue
		}
		if taken(accounts, username, account.ID) {
			fmt.Fprintln(out, localauth.ErrUsernameTaken.Error()+".")
			continue
		}
		return username, nil
	}
	return "", errors.New("no valid username entered; nothing was changed")
}

func taken(accounts []localauth.Account, username string, owner int64) bool {
	for _, account := range accounts {
		if account.Username == username && account.ID != owner {
			return true
		}
	}
	return false
}

func choosePassword(prompt prompter, out io.Writer) (string, error) {
	for range maxPromptAttempts {
		password, err := prompt.Secret("New password: ")
		if err != nil {
			return "", err
		}
		if err := localauth.ValidatePassword(password); err != nil {
			fmt.Fprintf(out, "%s.\n", err)
			continue
		}
		repeated, err := prompt.Secret("Repeat the password: ")
		if err != nil {
			return "", err
		}
		if repeated != password {
			fmt.Fprintln(out, "The passwords do not match.")
			continue
		}
		return password, nil
	}
	return "", errors.New("no valid password entered; nothing was changed")
}
