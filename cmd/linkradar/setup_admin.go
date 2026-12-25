package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/web"
	"golang.org/x/term"
)

// The installer connects stdin directly to its controlling terminal. Never
// read a password from the installation script, command arguments or .env.
func setupAdmin(ctx context.Context, cfg *config.Config) error {
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	var exists bool
	if err = pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM admin_users)").Scan(&exists); err != nil {
		return err
	}
	if exists {
		fmt.Println("已有管理员，保留原账号和密码。 Existing administrator unchanged.")
		return nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("请在交互终端运行 / Run in a terminal: docker compose exec web linkradar setup-admin")
	}
	// Ctrl+C cancels the command context but cannot unblock ReadPassword.
	// Restore echo before exiting even if the prompt is mid-read.
	state, err := term.GetState(fd)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = term.Restore(fd, state)
		fmt.Println()
		os.Exit(130)
	})
	fmt.Println("首次设置 · Create your LinkRadar administrator")
	user, pass, err := readOwner(os.Stdin, os.Stdout, func() ([]byte, error) { return term.ReadPassword(fd) })
	stop()
	if err != nil {
		return err
	}
	defer clear(pass)
	added, err := web.CreateFirstAdmin(ctx, pool, user, pass)
	if err != nil {
		return err
	}
	if !added {
		return errors.New("an administrator was created concurrently; existing account unchanged")
	}
	fmt.Println("管理员已创建。 Administrator created.")
	return nil
}

func readOwner(in io.Reader, out io.Writer, secret func() ([]byte, error)) (string, []byte, error) {
	reader := bufio.NewReader(in)
	var user string
	for {
		fmt.Fprint(out, "管理员用户名 / Username [admin]: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", nil, err
		}
		user = strings.TrimSpace(line)
		if user == "" {
			user = "admin"
		}
		if web.ValidAdminUsername(user) {
			break
		}
		fmt.Fprintln(out, "用户名无效 / Invalid username (max 64 bytes).")
	}
	for {
		fmt.Fprint(out, "密码（输入不显示，12–72 字节）/ Password (hidden, 12–72 bytes): ")
		pass, err := secret()
		fmt.Fprintln(out)
		if err != nil {
			return "", nil, err
		}
		if len(pass) < 12 || len(pass) > 72 || len(bytes.TrimSpace(pass)) == 0 {
			clear(pass)
			fmt.Fprintln(out, "密码不符合要求，请重试。 Invalid password, try again.")
			continue
		}
		fmt.Fprint(out, "再次输入密码 / Confirm password: ")
		confirm, err := secret()
		fmt.Fprintln(out)
		match := bytes.Equal(pass, confirm)
		clear(confirm)
		if err != nil {
			clear(pass)
			return "", nil, err
		}
		if match {
			return user, pass, nil
		}
		clear(pass)
		fmt.Fprintln(out, "两次输入不一致，请重试。 Passwords do not match, try again.")
	}
}
