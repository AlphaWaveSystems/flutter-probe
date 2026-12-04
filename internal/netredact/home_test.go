package netredact

import (
	"strings"
	"testing"
)

// The forms come from HOME, not from the account's name: a Windows home gives the backslash, the slash and the JSON forms.
func TestWindowsHomeFormsComeFromHOME(t *testing.T) {
	t.Setenv("HOME", `C:\Users\carol`)
	t.Setenv("USERPROFILE", `C:\Users\carol`)
	for in, want := range map[string]string{
		`C:\Users\carol\x`:              `~\x`,
		`C:/Users/carol/x`:              `~/x`,
		`{"p":"C:\\Users\\carol\\dev"}`: `{"p":"~\\dev"}`,
		`/mnt/c/Users/carol/x`:          `/mnt/c/~/x`,
		`c:\users\CAROL\x`:              `~\x`,
	} {
		if out := ScrubOwnHome(in); out != want {
			t.Errorf("%q -> %q, want %q", in, out, want)
		}
	}
	t.Setenv("HOME", "/Users/alice/") // a trailing slash
	if out := ScrubOwnHome("/Users/alice/Documents"); out != "~/Documents" {
		t.Errorf("a trailing slash: %q", out)
	}
}

// What comes after the name must end it, in any script; a folder that merely starts the same is kept.
func TestOwnHomeFolderNeedsAnEnd(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	for _, in := range []string{"/home/users/42", "/home/username", "/home/user2/x", "/home/user_x", "/home/user-x", "/home/user\u00e1", "/home/user\u4e2d", "xUsers/user", "/Xhome/user2"} {
		if out := ScrubOwnHome(in); out != in {
			t.Errorf("%q changed: %q", in, out)
		}
	}
	for in, want := range map[string]string{"/home/user": "~", "/home/user/x": "~/x", "see /home/user, ok": "see ~, ok", "(/home/user)": "(~)", "/home/user\nnext": "~\nnext", "/home/user/\u00e1": "~/\u00e1"} {
		if out := ScrubOwnHome(in); out != want {
			t.Errorf("%q -> %q, want %q", in, out, want)
		}
	}
	// a large text of near misses is scanned in one pass
	text := strings.Repeat("/home/users;", 1<<17)
	if out := ScrubOwnHome(text); out != text {
		t.Error("near misses were changed")
	}
}

// A HOME that names no real folder replaces nothing.
func TestAnEmptyOrShortHomeReplacesNothing(t *testing.T) {
	text := "see /a/b/c and /home and /h/x and a/b and / and \\ and ~/x"
	for _, h := range []string{"", "/", "/h", "/home", "/a", `\`} {
		t.Setenv("HOME", h)
		t.Setenv("USERPROFILE", h)
		if out := ScrubOwnHome(text); out != text {
			t.Errorf("HOME=%q changed the text: %q", h, out)
		}
	}
}

// A login name that carries a domain gives the folder of the name; a drive form is not looked for inside a longer word; a HOME of four
// characters is too short to replace.
func TestLoginDomainDriveWordAndShortHome(t *testing.T) {
	saved := CurrentUserName
	t.Cleanup(func() { CurrentUserName = saved })
	CurrentUserName = func() string { return `CORP\carol` }
	t.Setenv("HOME", "/nowhere/else/entirely")
	if out := ScrubOwnHome("/Users/carol/x and C:/Users/carol/y"); out != "~/x and C:~/y" {
		t.Errorf("domain login: %q", out)
	}
	CurrentUserName = func() string { return "" }
	t.Setenv("HOME", `C:\Users\carol`)
	if out := ScrubOwnHome(`xC:/Users/carol/x and C:/Users/carol/y`); out != "xC:~/x and ~/y" {
		t.Errorf("a drive form inside a word: %q", out)
	}
	t.Setenv("HOME", "/a/b")
	if out := ScrubOwnHome("/a/b/c and x/a/b"); out != "/a/b/c and x/a/b" {
		t.Errorf("a short HOME: %q", out)
	}
}

// The own folder written percent-encoded (in a query value) is replaced, from HOME and from the account name.
func TestOwnHomeFolderIsReplacedPercentEncoded(t *testing.T) {
	t.Setenv("HOME", "/srv/people/dana")
	for in, want := range map[string]string{
		"https://x.test/p?path=%2Fsrv%2Fpeople%2Fdana%2Fx": "https://x.test/p?path=~%2Fx",
		"%2fSRV%2fpeople%2fDANA":                           "~",
	} {
		if out := ScrubOwnHome(in); out != want {
			t.Errorf("%q -> %q, want %q", in, out, want)
		}
	}
	t.Setenv("HOME", `C:\Users\carol`)
	for in, want := range map[string]string{
		"?p=%5CUsers%5Ccarol%5Cx":   "?p=~%5Cx",
		"?p=C:%5CUsers%5Ccarol%5Cx": "?p=~%5Cx",
		"?p=%2FUsers%2Fcarol%2Fx":   "?p=~%2Fx",
		"?p=%5CUsers%5Ccarolyn%5Cx": "?p=%5CUsers%5Ccarolyn%5Cx",
	} {
		if out := ScrubOwnHome(in); out != want {
			t.Errorf("%q -> %q, want %q", in, out, want)
		}
	}
}
