package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Pairing: the phone shows a short code, and Studio trades it for the agent token (POST /probe/pair), then connects with that token and
// saves it like a pasted one. The token never reaches the window, a log or an error text, and neither does the code.

const (
	pairCodeDigits    = 8
	pairBodyLimit     = 4 << 10
	pairTokenMax      = 256
	pairTimeout       = 5 * time.Second
	pairStatusTimeout = 3 * time.Second
)

const (
	pairRefusedText  = "The phone did not accept the code. Open the pairing screen again on the phone."
	pairUnusableText = "The phone answered, but not in a form Studio can use. Open the pairing screen again on the phone."
	pairCodeText     = "The pairing code is 8 digits, as shown on the phone."
)

// normalizePairCode drops the spaces and hyphens a person may type for readability and returns the digits, or false when what is left is not
// exactly 8 ASCII digits.
func normalizePairCode(code string) (string, bool) {
	code = strings.NewReplacer(" ", "", "-", "").Replace(code)
	if len(code) != pairCodeDigits {
		return "", false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return "", false
		}
	}
	return code, true
}

// pairClient is an HTTP client that does not follow a redirect (a phone must not send the code or the answer elsewhere) and does not use a proxy.
func pairClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func pairURL(host string, port int, path string) string {
	return "http://" + net.JoinHostPort(wifiHostKey(host), strconv.Itoa(port)) + path
}

// readLimited reads at most limit bytes and reports false when the body is longer.
func readLimited(r io.Reader, limit int64) ([]byte, bool) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, false
	}
	return b, true
}

// validPairToken: a non-empty token of at most 256 printable ASCII characters (no space).
func validPairToken(t string) bool {
	if t == "" || len(t) > pairTokenMax {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] < 0x21 || t[i] > 0x7e {
			return false
		}
	}
	return true
}

// PairWiFi trades the pairing code shown on the phone for the agent token, connects with it and, once the connection was accepted, saves the
// token for the device in the keychain. Every check ConnectWiFi makes applies (the host and port rules, the local-network rule, the attempt
// limit): the host is checked here before the code is sent, and the connection goes through ConnectWiFi itself.
func (a *App) PairWiFi(host string, port int, code string, device string) (ConnectionStatus, error) {
	host = strings.TrimSpace(host)
	digits, ok := normalizePairCode(code)
	if !ok {
		return ConnectionStatus{}, sentence(pairCodeText)
	}
	if err := validateWiFiHostPort(host, port); err != nil {
		return ConnectionStatus{}, err
	}
	if err := a.wifiLimit.allow(); err != nil {
		return ConnectionStatus{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, pairTimeout)
	defer cancel()
	if err := a.checkWiFiTarget(ctx, host); err != nil {
		return ConnectionStatus{}, err
	}
	token, err := requestPairToken(ctx, host, port, digits)
	if err != nil {
		return ConnectionStatus{}, err
	}
	connect := a.connectWiFi
	if connect == nil {
		connect = a.ConnectWiFi
	}
	st, err := connect(wifiHostKey(host), port, token)
	if err != nil {
		return st, errors.New(redactToken(err.Error(), token))
	}
	// A keychain that refuses the save (or a blank device name) does not undo the connection; the window asks WiFiTokenSaved and says so.
	_ = a.SaveWiFiToken(device, token)
	return st, nil
}

// sentence makes an error out of a sentence that is shown to the person as it is (capitalised, with its full stop).
func sentence(text string) error { return fmt.Errorf("%s", text) }

// requestPairToken sends the code and returns the token. Its errors never hold the code or the token.
func requestPairToken(ctx context.Context, host string, port int, digits string) (string, error) {
	body, _ := json.Marshal(map[string]string{"code": digits})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pairURL(host, port, "/probe/pair"), strings.NewReader(string(body)))
	if err != nil {
		return "", sentence(pairUnusableText)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := pairClient(pairTimeout).Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach an agent at %s:%d. %s", host, port, wifiHint(host, port, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", sentence(pairRefusedText)
	}
	raw, ok := readLimited(resp.Body, pairBodyLimit)
	if !ok {
		return "", sentence(pairUnusableText)
	}
	var out struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &out) != nil || !validPairToken(out.Token) {
		return "", sentence(pairUnusableText)
	}
	return out.Token, nil
}

// WiFiPairingOpen reports whether the phone at host:port says it is showing a pairing code right now (GET /probe/status, no token). Anything
// that goes wrong, and a status without the flag, is false.
func (a *App) WiFiPairingOpen(host string, port int) (bool, error) {
	host = strings.TrimSpace(host)
	if err := validateWiFiHostPort(host, port); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, pairStatusTimeout)
	defer cancel()
	if err := a.checkWiFiTarget(ctx, host); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pairURL(host, port, "/probe/status"), nil)
	if err != nil {
		return false, nil
	}
	resp, err := pairClient(pairStatusTimeout).Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}
	raw, ok := readLimited(resp.Body, pairBodyLimit)
	if !ok {
		return false, nil
	}
	var st struct {
		Pairing bool `json:"pairing"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return false, nil
	}
	return st.Pairing, nil
}
