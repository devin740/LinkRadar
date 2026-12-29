package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"golang.org/x/crypto/bcrypt"
)

func TestOwnerPrompt(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"\n", "admin"}, {"  owner  \n", "owner"}, {strings.Repeat("x", 65) + "\n管理者\n", "管理者"},
	} {
		const password = "  sample! pass$1 "
		answers := []string{"short", strings.Repeat("x", 73), password, "wrong", password, password}
		var out bytes.Buffer
		user, pass, err := readOwner(strings.NewReader(tc.input), &out, func() ([]byte, error) {
			if len(answers) == 0 {
				return nil, io.EOF
			}
			a := answers[0]
			answers = answers[1:]
			return []byte(a), nil
		})
		if err != nil || user != tc.want || string(pass) != password || len(answers) != 0 || strings.Contains(out.String(), password) {
			t.Fatal("invalid prompt handling", err)
		}
	}
}

func TestOwnerPromptInterrupted(t *testing.T) {
	for _, line := range []string{"", "admin\n"} {
		if _, _, err := readOwner(strings.NewReader(line), io.Discard, func() ([]byte, error) { return nil, io.EOF }); err == nil {
			t.Error("accepted missing input")
		}
	}
}

func TestSetupAdminPreservesExistingOwner(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	pass := []byte("test-password-only")
	if added, err := web.CreateFirstAdmin(ctx, db, "owner", pass); err != nil || !added {
		t.Fatal(added, err)
	}
	for _, name := range []string{"owner", "other"} {
		if added, err := web.CreateFirstAdmin(ctx, db, name, []byte("replacement-test")); err != nil || added {
			t.Fatal(added, err)
		}
	}
	var hash string
	if err := db.QueryRow(ctx, "SELECT password_hash FROM admin_users WHERE username='owner' AND NOT must_change_password").Scan(&hash); err != nil || bcrypt.CompareHashAndPassword([]byte(hash), pass) != nil {
		t.Fatal("unexpected credentials", err)
	}
}
