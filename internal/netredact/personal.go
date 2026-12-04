package netredact

import (
	"os"
	"os/user"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	// A home folder: /Users/x, /home/x (any case), C:\Users\x and C:/Users/x (any case), /root and /var/root, (also behind file:// or file://localhost, which stay), and the same with its slashes percent-encoded (%2FUsers%2Fx). A name with a space in it ends at the space.
	homePathPattern = regexp.MustCompile(`(?i:(?:/(?:users|home)/[^/\s"'<>]+|/(?:var/)?root\b|[a-z]:[\\/]users[\\/][^\\/\s"'<>]+|%2f(?:users|home)%2f(?:[^%\s"'<>/]|%(?:[013-9a-f][0-9a-f]|2[0-9a-e]))+))`)
)

// ScrubPersonal replaces an email address and the home-directory part of a path, because a failure text can hold the name of the
// person who ran the test. The gate does not do this: for chat, an email or a path is ordinary text the person typed.
func ScrubPersonal(s string) string {
	s = emailPattern.ReplaceAllString(s, "[email]")
	s = homePathPattern.ReplaceAllString(s, "~")
	// This account's own home folder, wherever it is (/srv/people/alice, /Volumes/data/alice), with a boundary on its right and in the
	// forms ScrubOwnHome handles.
	return ScrubOwnHome(s)
}

// ScrubPersonalText is ScrubPersonal for text a person writes or reads as code (a chat turn and its reply, which hold test files with
// routes and URLs in them): an email address is replaced, and this account's own home folder, which can be told from a route, and
// nothing else that looks like a path. (A path of another account is not guessed at here: `/home/settings` is a route.)
func ScrubPersonalText(s string) string {
	return ScrubOwnHome(emailPattern.ReplaceAllString(s, "[email]"))
}

// ScrubOwnHome replaces this account's own home folder with ~: the folder os.UserHomeDir names (also written with `/` for `\`, and with
// its slashes escaped for JSON), and `/Users/<name>`, `/home/<name>` and `\Users\<name>` for the account's name, found wherever they
// are, also behind a mount prefix (`/host_mnt/Users/me`, `/mnt/c/Users/me`, `/Volumes/Macintosh HD/Users/me`) and in a URL: the account's
// own name is the point, so no rule about what comes before it applies. Only the folder part is replaced, so the slash before it stays
// (`https://h/Users/me/x` is `https://h/~/x`). What comes after the name must end it (`/home/users/42` is not `/home/user`).
func ScrubOwnHome(s string) string {
	home, _ := os.UserHomeDir()
	for len(home) > 1 && (strings.HasSuffix(home, "/") || strings.HasSuffix(home, `\`)) {
		home = home[:len(home)-1]
	}
	var forms []string
	add := func(f string) {
		forms = append(forms, f, strings.ReplaceAll(f, "/", `\/`), strings.ReplaceAll(f, `\`, `\\`),
			strings.ReplaceAll(strings.ReplaceAll(f, "/", "%2F"), `\`, "%5C")) // and percent-encoded, as in a query value
	}
	if len(home) > 4 && strings.Count(home, "/")+strings.Count(home, `\`) >= 2 {
		add(home)
		add(strings.ReplaceAll(home, `\`, "/"))
	}
	names := map[string]bool{}
	if me := CurrentUserName(); me != "" {
		names[me[strings.LastIndexAny(me, `\/`)+1:]] = true // a Windows login can be DOMAIN\name
	}
	if cut := strings.LastIndexAny(home, `/\`); cut > 0 {
		parent := home[:cut]
		if parent = parent[strings.LastIndexAny(parent, `/\`)+1:]; strings.EqualFold(parent, "Users") || strings.EqualFold(parent, "home") {
			names[home[cut+1:]] = true
		}
	}
	for n := range names {
		if n != "" {
			add("/Users/" + n)
			add("/home/" + n)
			add(`\Users\` + n)
		}
	}
	sort.SliceStable(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) }) // the longest form first (`C:/Users/me` before `/Users/me`)
	for _, f := range forms {
		s = replaceFolder(s, f)
	}
	return s
}

// replaceFolder replaces each occurrence of the folder f (compared without regard to ASCII case) in s with ~, where what follows ends a
// name (the end, or a character that is not a letter, a digit, `_` or `-`). A folder that starts with a separator keeps it when something
// comes right before it (`https://h/Users/me` is `https://h/~`), so only the folder part is replaced; one that starts with a drive letter
// is not looked for inside a longer word.
func replaceFolder(s, f string) string {
	if f == "" || len(s) < len(f) {
		return s
	}
	lead := 0 // the separator the folder starts with (`/`, `\` or the two characters of `\/`)
	switch {
	case strings.HasPrefix(f, `\/`), strings.HasPrefix(f, `\\`):
		lead = 2
	case f[0] == '/' || f[0] == '\\':
		lead = 1
	}
	var b strings.Builder
	at := 0
	for i := 0; i+len(f) <= len(s); {
		if !strings.EqualFold(s[i:i+len(f)], f) || len(s[i:i+len(f)]) != len(f) {
			i++
			continue
		}
		end := i + len(f)
		if end < len(s) {
			r, _ := utf8.DecodeRuneInString(s[end:])
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
				i++
				continue
			}
		}
		if lead == 0 && i > 0 && isAlnum(s[i-1]) {
			i++
			continue
		}
		b.WriteString(s[at:i])
		if lead > 0 && i > 0 && !strings.ContainsRune(" \t\r\n\"'`(<[{,;=:|", rune(s[i-1])) {
			b.WriteString(s[i : i+lead]) // keep the separator that joins it to what comes before
		}
		b.WriteString("~")
		at, i = end, end
	}
	if at == 0 {
		return s
	}
	b.WriteString(s[at:])
	return b.String()
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// CurrentUserName is this account's login name (on Windows possibly DOMAIN\name), or "". A variable so a test can name an account.
var CurrentUserName = func() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return os.Getenv("USER")
}
