package client

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AuthMode selects how the client authenticates with the Hikvision device.
type AuthMode string

const (
	AuthAuto    AuthMode = "auto"
	AuthSession AuthMode = "session"
	AuthDigest  AuthMode = "digest"
)

// Config controls Client construction.
type Config struct {
	BaseURL        string
	Username       string
	Password       string
	AuthMode       AuthMode
	Insecure       bool
	CACertPEM      string
	Timeout        time.Duration
	MaxConcurrency int
}

// PatchResult reports the outcome of PatchXML.
type PatchResult struct {
	Doc            *XMLNode
	Changed        bool
	RebootRequired bool
}

type digestChallenge struct {
	realm     string
	nonce     string
	opaque    string
	qop       string
	algorithm string
}

// Client talks to a Hikvision NVR or IP camera over ISAPI.
//
// It supports both modern Hikvision session authentication (salted iterated
// SHA-256 challenge-response via /ISAPI/Security/sessionLogin + WebSession
// cookie + SessionTag) and RFC 2617/7616 HTTP Digest authentication.
//
// Initial authentication is serialized and circuit-broken on 401 so parallel
// OpenTofu refreshes never hammer the device and trigger Hikvision's 30-minute
// illegal-login lockout.
type Client struct {
	baseURL  string
	username string
	password string
	authMode AuthMode

	httpClient *http.Client
	jar        http.CookieJar

	// authMu serializes initial login / re-auth and protects auth state.
	authMu         sync.Mutex
	activeMode     AuthMode
	sessionTag     string
	digest         *digestChallenge
	digestNC       atomic.Uint32
	authBrokenErr  error

	// writeMu serializes read-modify-write PUTs so embedded PoE camera proxies
	// do not race and return transient deviceBusy errors.
	writeMu sync.Mutex
}

// New constructs a hardened Hikvision ISAPI client.
func New(cfg Config) (*Client, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 2
	}
	if cfg.AuthMode == "" {
		cfg.AuthMode = AuthAuto
	}

	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxConnsPerHost = cfg.MaxConcurrency
	tr.MaxIdleConnsPerHost = cfg.MaxConcurrency

	tlsCfg := &tls.Config{InsecureSkipVerify: cfg.Insecure}
	if cfg.CACertPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(cfg.CACertPEM)) {
			return nil, fmt.Errorf("failed to parse ca_cert_pem")
		}
		tlsCfg.RootCAs = pool
	}
	tr.TLSClientConfig = tlsCfg

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	return &Client{
		baseURL:  strings.TrimRight(cfg.BaseURL, "/"),
		username: cfg.Username,
		password: cfg.Password,
		authMode: cfg.AuthMode,
		jar:      jar,
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   cfg.Timeout,
			Jar:       jar,
		},
	}, nil
}

// GetXML fetches an ISAPI path and parses the XML response into an XMLNode.
func (c *Client) GetXML(ctx context.Context, path string) (*XMLNode, error) {
	body, status, err := c.do(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, formatISAPIError(http.MethodGet, path, status, body)
	}
	return ParseXML(body)
}

// PatchXML performs a serialized read-modify-write against an ISAPI XML
// endpoint. It GETs the current document, calls mutate, and only issues a PUT
// if mutate reports changed=true.
func (c *Client) PatchXML(ctx context.Context, path string, mutate func(doc *XMLNode) (changed bool, err error)) (*PatchResult, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	body, status, err := c.do(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, formatISAPIError(http.MethodGet, path, status, body)
	}
	doc, err := ParseXML(body)
	if err != nil {
		return nil, err
	}

	changed, err := mutate(doc)
	if err != nil {
		return nil, err
	}
	if !changed {
		return &PatchResult{Doc: doc, Changed: false}, nil
	}

	payload, err := doc.Marshal()
	if err != nil {
		return nil, fmt.Errorf("marshal xml for %s: %w", path, err)
	}
	putBody, putStatus, err := c.do(ctx, http.MethodPut, path, payload, "application/xml")
	if err != nil {
		return nil, err
	}
	if putStatus < 200 || putStatus >= 300 {
		return nil, formatISAPIError(http.MethodPut, path, putStatus, putBody)
	}

	rebootRequired, err := checkResponseStatus(http.MethodPut, path, putStatus, putBody)
	if err != nil {
		return nil, err
	}

	// Read-after-write: fetch the persisted XML so callers can detect silent
	// firmware clamping or normalization immediately during apply.
	verifyBody, verifyStatus, err := c.do(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, fmt.Errorf("read-after-write GET %s: %w", path, err)
	}
	if verifyStatus < 200 || verifyStatus >= 300 {
		return nil, formatISAPIError(http.MethodGet, path, verifyStatus, verifyBody)
	}
	actualDoc, err := ParseXML(verifyBody)
	if err != nil {
		return nil, fmt.Errorf("parse read-after-write XML for %s: %w", path, err)
	}

	return &PatchResult{
		Doc:            actualDoc,
		Changed:        true,
		RebootRequired: rebootRequired,
	}, nil
}

// ensureAuth performs single-flight authentication before any resource request.
// If authentication fails with 401/lockout, the error is cached so parallel
// OpenTofu goroutines abort immediately instead of tripping Hikvision's
// illegal-login lockout.
func (c *Client) ensureAuth(ctx context.Context) error {
	c.authMu.Lock()
	defer c.authMu.Unlock()

	if c.authBrokenErr != nil {
		return c.authBrokenErr
	}
	if c.activeMode != "" {
		return nil
	}

	switch c.authMode {
	case AuthSession:
		if err := c.loginSessionLocked(ctx); err != nil {
			c.authBrokenErr = err
			return err
		}
		c.activeMode = AuthSession
		return nil

	case AuthDigest:
		if err := c.probeDigestLocked(ctx); err != nil {
			c.authBrokenErr = err
			return err
		}
		c.activeMode = AuthDigest
		return nil

	case AuthAuto:
		// First check sessionLogin capabilities (unauthenticated, zero lockout risk).
		capDoc, capStatus, err := c.fetchSessionCapLocked(ctx)
		if err == nil && capStatus == http.StatusOK && capDoc != nil {
			if err := c.loginSessionWithCapLocked(ctx, capDoc); err == nil {
				c.activeMode = AuthSession
				return nil
			} else {
				// If the device rejected credentials or locked the account, do NOT
				// fall through to Digest and double-count failed login attempts.
				var authErr *AuthError
				if errors.As(err, &authErr) {
					c.authBrokenErr = err
					return err
				}
			}
		}

		// Fall back to HTTP Digest (older firmware without sessionLogin).
		if err := c.probeDigestLocked(ctx); err != nil {
			c.authBrokenErr = err
			return err
		}
		c.activeMode = AuthDigest
		return nil

	default:
		return fmt.Errorf("unsupported auth_mode %q (expected auto, session, or digest)", c.authMode)
	}
}

func (c *Client) fetchSessionCapLocked(ctx context.Context) (*XMLNode, int, error) {
	rand8, err := randomDigits(8)
	if err != nil {
		return nil, 0, err
	}
	q := url.Values{}
	q.Set("username", c.username)
	q.Set("random", rand8)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/ISAPI/Security/sessionLogin/capabilities?"+q.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("If-Modified-Since", "0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	doc, err := ParseXML(body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return doc, resp.StatusCode, nil
}

func (c *Client) loginSessionLocked(ctx context.Context) error {
	capDoc, status, err := c.fetchSessionCapLocked(ctx)
	if err != nil {
		return fmt.Errorf("fetch sessionLogin capabilities: %w", err)
	}
	if status != http.StatusOK || capDoc == nil {
		return fmt.Errorf("sessionLogin not supported by device (HTTP %d); try auth_mode = \"digest\"", status)
	}
	return c.loginSessionWithCapLocked(ctx, capDoc)
}

func (c *Client) loginSessionWithCapLocked(ctx context.Context, capDoc *XMLNode) error {
	sessionID, _ := capDoc.Get("sessionID")
	challenge, _ := capDoc.Get("challenge")
	salt, _ := capDoc.Get("salt")
	iterStr, _ := capDoc.Get("iterations")
	irrevStr, _ := capDoc.Get("isIrreversible")
	ver, _ := capDoc.Get("sessionIDVersion")
	longTerm, _ := capDoc.Get("isSessionIDValidLongTerm")
	supportTagStr, _ := capDoc.Get("isSupportSessionTag")

	iterations, err := strconv.Atoi(strings.TrimSpace(iterStr))
	if err != nil || iterations <= 0 {
		iterations = 100
	}
	irreversible := strings.EqualFold(strings.TrimSpace(irrevStr), "true")
	if longTerm == "" {
		longTerm = "false"
	}
	supportTag := strings.EqualFold(strings.TrimSpace(supportTagStr), "true")

	encodedPwd := encodeSessionPassword(c.username, c.password, salt, challenge, iterations, irreversible)

	var body bytes.Buffer
	body.WriteString("<SessionLogin><userName>")
	_ = xml.EscapeText(&body, []byte(c.username))
	body.WriteString("</userName><password>")
	body.WriteString(encodedPwd)
	body.WriteString("</password><sessionID>")
	_ = xml.EscapeText(&body, []byte(sessionID))
	body.WriteString("</sessionID><isSessionIDValidLongTerm>")
	_ = xml.EscapeText(&body, []byte(longTerm))
	body.WriteString("</isSessionIDValidLongTerm>")
	if ver != "" {
		body.WriteString("<sessionIDVersion>")
		_ = xml.EscapeText(&body, []byte(ver))
		body.WriteString("</sessionIDVersion>")
	}
	if supportTag {
		body.WriteString("<isNeedSessionTag>true</isNeedSessionTag>")
	}
	body.WriteString("</SessionLogin>")

	loginURL := fmt.Sprintf("%s/ISAPI/Security/sessionLogin?timeStamp=%d", c.baseURL, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, bytes.NewReader(body.Bytes()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/xml")
	req.Header.Set("If-Modified-Since", "0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("sessionLogin request failed: %w", err)
	}
	respBody, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return err
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return parseAuthError(resp.StatusCode, respBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatISAPIError(http.MethodPost, "/ISAPI/Security/sessionLogin", resp.StatusCode, respBody)
	}

	if doc, err := ParseXML(respBody); err == nil {
		if sv, ok := doc.Get("statusValue"); ok && sv != "" && sv != "200" {
			return parseAuthError(resp.StatusCode, respBody)
		}
		if tag, ok := doc.Get("sessionTag"); ok && tag != "" {
			c.sessionTag = tag
		}
	}
	return nil
}

func (c *Client) probeDigestLocked(ctx context.Context) error {
	// Clear any cookies so the device returns a clean Digest challenge.
	if u, err := url.Parse(c.baseURL); err == nil {
		c.jar.SetCookies(u, nil)
	}
	// Send an unauthenticated GET probe to retrieve WWW-Authenticate without
	// consuming a failed password attempt.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/ISAPI/System/deviceInfo", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		// Unauthenticated endpoint or auth disabled on device.
		return nil
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("digest auth probe failed with HTTP %d", resp.StatusCode)
	}

	ch, err := parseDigestHeader(resp.Header.Values("WWW-Authenticate"))
	if err != nil {
		return err
	}
	c.digest = ch
	c.digestNC.Store(0)

	// Verify credentials once before unleashing parallel OpenTofu refreshes.
	authHdr, err := c.buildDigestHeader(ch, http.MethodGet, "/ISAPI/System/deviceInfo")
	if err != nil {
		return err
	}
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/ISAPI/System/deviceInfo", nil)
	if err != nil {
		return err
	}
	req2.Header.Set("Authorization", authHdr)
	resp2, err := c.httpClient.Do(req2)
	if err != nil {
		return err
	}
	body2, err := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if err != nil {
		return err
	}
	if resp2.StatusCode == http.StatusUnauthorized {
		return parseAuthError(resp2.StatusCode, body2)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, contentType string) ([]byte, int, error) {
	if err := c.ensureAuth(ctx); err != nil {
		return nil, 0, err
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	fullURL := c.baseURL + path

	// Retry once on transient GET EOF/reset or stale Digest nonce.
	maxAttempts := 2
	for attempt := 0; attempt < maxAttempts; attempt++ {
		c.authMu.Lock()
		mode := c.activeMode
		stag := c.sessionTag
		ch := c.digest
		c.authMu.Unlock()

		req, err := http.NewRequestWithContext(ctx, method, fullURL, bytes.NewReader(body))
		if err != nil {
			return nil, 0, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if mode == AuthSession && stag != "" {
			req.Header.Set("SessionTag", stag)
		} else if mode == AuthDigest && ch != nil {
			authHdr, err := c.buildDigestHeader(ch, method, req.URL.RequestURI())
			if err != nil {
				return nil, 0, err
			}
			req.Header.Set("Authorization", authHdr)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			if method == http.MethodGet && attempt == 0 && (errors.Is(err, io.EOF) || strings.Contains(err.Error(), "connection reset")) {
				continue
			}
			return nil, 0, err
		}
		respBody, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, resp.StatusCode, readErr
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			if mode == AuthDigest {
				if newCh, stale := parseStaleDigestHeader(resp.Header.Values("WWW-Authenticate")); newCh != nil && stale {
					c.authMu.Lock()
					c.digest = newCh
					c.digestNC.Store(0)
					c.authMu.Unlock()
					continue
				}
			}
			// Do not loop on bad credentials; trip circuit breaker.
			authErr := parseAuthError(resp.StatusCode, respBody)
			c.authMu.Lock()
			c.authBrokenErr = authErr
			c.authMu.Unlock()
			return nil, resp.StatusCode, authErr
		}

		return respBody, resp.StatusCode, nil
	}

	return nil, 0, fmt.Errorf("request %s %s exhausted retries", method, path)
}

// AuthError represents a credential rejection or account lockout from the NVR.
type AuthError struct {
	StatusCode int
	Message    string
}

func (e *AuthError) Error() string {
	return e.Message
}

func parseAuthError(status int, body []byte) *AuthError {
	if doc, err := ParseXML(body); err == nil {
		lockStatus, _ := doc.Get("lockStatus")
		unlockTime, _ := doc.Get("unlockTime")
		retryTime, _ := doc.Get("retryLoginTime")
		statusStr, _ := doc.Get("statusString")

		if strings.EqualFold(lockStatus, "lock") {
			return &AuthError{
				StatusCode: status,
				Message:    fmt.Sprintf("Hikvision account is locked (unlockTime=%ss); wait before retrying", unlockTime),
			}
		}
		if retryTime != "" {
			return &AuthError{
				StatusCode: status,
				Message:    fmt.Sprintf("Hikvision authentication failed (HTTP %d, %s login attempts remaining before lockout)", status, retryTime),
			}
		}
		if statusStr != "" {
			return &AuthError{
				StatusCode: status,
				Message:    fmt.Sprintf("Hikvision authentication failed (HTTP %d): %s", status, statusStr),
			}
		}
	}
	return &AuthError{
		StatusCode: status,
		Message:    fmt.Sprintf("Hikvision authentication failed (HTTP %d): check username, password, and auth_mode", status),
	}
}

func encodeSessionPassword(username, password, salt, challenge string, iterations int, irreversible bool) string {
	shaHex := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	if irreversible {
		cur := shaHex(username + salt + password)
		cur = shaHex(cur + challenge)
		for i := 2; i < iterations; i++ {
			cur = shaHex(cur)
		}
		return cur
	}
	cur := shaHex(password) + challenge
	for i := 1; i < iterations; i++ {
		cur = shaHex(cur)
	}
	return cur
}

func randomDigits(n int) (string, error) {
	var b strings.Builder
	ten := big.NewInt(10)
	for i := 0; i < n; i++ {
		d, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		if i == 0 && d.Int64() == 0 {
			b.WriteByte('1')
		} else {
			b.WriteByte(byte('0' + d.Int64()))
		}
	}
	return b.String(), nil
}

func parseDigestHeader(headers []string) (*digestChallenge, error) {
	ch, _ := parseStaleDigestHeader(headers)
	if ch == nil {
		return nil, fmt.Errorf("device did not return a Digest WWW-Authenticate challenge")
	}
	return ch, nil
}

func parseStaleDigestHeader(headers []string) (*digestChallenge, bool) {
	for _, h := range headers {
		if len(h) >= 7 && strings.EqualFold(h[:7], "Digest ") {
			p := parseDigestParams(h[7:])
			if p["realm"] == "" || p["nonce"] == "" {
				continue
			}
			alg := strings.ToUpper(p["algorithm"])
			if alg == "" {
				alg = "MD5"
			}
			qop := ""
			for _, candidate := range strings.Split(p["qop"], ",") {
				if strings.TrimSpace(candidate) == "auth" {
					qop = "auth"
					break
				}
			}
			stale := strings.EqualFold(p["stale"], "true")
			return &digestChallenge{
				realm:     p["realm"],
				nonce:     p["nonce"],
				opaque:    p["opaque"],
				qop:       qop,
				algorithm: alg,
			}, stale
		}
	}
	return nil, false
}

func parseDigestParams(challenge string) map[string]string {
	params := make(map[string]string)
	s := challenge
	for len(s) > 0 {
		s = strings.TrimLeft(s, " \t,")
		if s == "" {
			break
		}
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		s = strings.TrimLeft(s[eq+1:], " \t")
		var val string
		if len(s) > 0 && s[0] == '"' {
			s = s[1:]
			var b strings.Builder
			for len(s) > 0 {
				if s[0] == '\\' && len(s) > 1 {
					b.WriteByte(s[1])
					s = s[2:]
					continue
				}
				if s[0] == '"' {
					s = s[1:]
					break
				}
				b.WriteByte(s[0])
				s = s[1:]
			}
			val = b.String()
		} else {
			comma := strings.IndexByte(s, ',')
			if comma < 0 {
				val = strings.TrimSpace(s)
				s = ""
			} else {
				val = strings.TrimSpace(s[:comma])
				s = s[comma+1:]
			}
		}
		params[key] = val
	}
	return params
}

func (c *Client) buildDigestHeader(ch *digestChallenge, method, uri string) (string, error) {
	newHash := func() (hash.Hash, error) {
		switch ch.algorithm {
		case "MD5", "MD5-SESS":
			return md5.New(), nil
		case "SHA-256", "SHA-256-SESS":
			return sha256.New(), nil
		default:
			return nil, fmt.Errorf("unsupported digest algorithm %q", ch.algorithm)
		}
	}
	hashHex := func(data string) (string, error) {
		h, err := newHash()
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(h, data)
		return hex.EncodeToString(h.Sum(nil)), nil
	}

	cnonceBytes := make([]byte, 8)
	if _, err := rand.Read(cnonceBytes); err != nil {
		return "", err
	}
	cnonce := hex.EncodeToString(cnonceBytes)
	nc := fmt.Sprintf("%08x", c.digestNC.Add(1))

	ha1, err := hashHex(c.username + ":" + ch.realm + ":" + c.password)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(ch.algorithm, "-SESS") {
		ha1, err = hashHex(ha1 + ":" + ch.nonce + ":" + cnonce)
		if err != nil {
			return "", err
		}
	}
	ha2, err := hashHex(method + ":" + uri)
	if err != nil {
		return "", err
	}

	var response string
	if ch.qop != "" {
		response, err = hashHex(ha1 + ":" + ch.nonce + ":" + nc + ":" + cnonce + ":" + ch.qop + ":" + ha2)
	} else {
		response, err = hashHex(ha1 + ":" + ch.nonce + ":" + ha2)
	}
	if err != nil {
		return "", err
	}

	parts := []string{
		fmt.Sprintf(`username="%s"`, escapeQuotes(c.username)),
		fmt.Sprintf(`realm="%s"`, escapeQuotes(ch.realm)),
		fmt.Sprintf(`nonce="%s"`, escapeQuotes(ch.nonce)),
		fmt.Sprintf(`uri="%s"`, escapeQuotes(uri)),
		fmt.Sprintf(`algorithm=%s`, ch.algorithm),
		fmt.Sprintf(`response="%s"`, response),
	}
	if ch.opaque != "" {
		parts = append(parts, fmt.Sprintf(`opaque="%s"`, escapeQuotes(ch.opaque)))
	}
	if ch.qop != "" {
		parts = append(parts,
			fmt.Sprintf(`qop=%s`, ch.qop),
			fmt.Sprintf(`nc=%s`, nc),
			fmt.Sprintf(`cnonce="%s"`, cnonce),
		)
	}

	return "Digest " + strings.Join(parts, ", "), nil
}

func escapeQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, `\"`)
}

// checkResponseStatus inspects Hikvision's <ResponseStatus> XML on 2xx PUTs.
// statusCode 1 = OK, 7 = Reboot Required, anything else = device error.
func checkResponseStatus(method, path string, status int, body []byte) (rebootRequired bool, err error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return false, nil
	}
	doc, parseErr := ParseXML(body)
	if parseErr != nil || doc.Name != "ResponseStatus" {
		return false, nil
	}
	code, _ := doc.Get("statusCode")
	switch code {
	case "", "1":
		return false, nil
	case "7":
		return true, nil
	default:
		statusStr, _ := doc.Get("statusString")
		subStatus, _ := doc.Get("subStatusCode")
		return false, fmt.Errorf("ISAPI %s %s rejected (HTTP %d, statusCode=%s): %s (%s)", method, path, status, code, statusStr, subStatus)
	}
}

func formatISAPIError(method, path string, status int, body []byte) error {
	if doc, err := ParseXML(body); err == nil {
		statusStr, _ := doc.Get("statusString")
		subStatus, _ := doc.Get("subStatusCode")
		if statusStr != "" || subStatus != "" {
			return fmt.Errorf("ISAPI %s %s failed (HTTP %d): %s (%s)", method, path, status, statusStr, subStatus)
		}
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 200 {
		snippet = snippet[:200] + "..."
	}
	return fmt.Errorf("ISAPI %s %s failed (HTTP %d): %s", method, path, status, snippet)
}
