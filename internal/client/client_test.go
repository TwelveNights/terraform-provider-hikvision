package client

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const sampleSupplementLight = `<?xml version="1.0" encoding="UTF-8"?>
<SupplementLight version="2.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<supplementLightMode>eventIntelligence</supplementLightMode>
<mixedLightBrightnessRegulatMode>auto</mixedLightBrightnessRegulatMode>
<whiteLightBrightness>100</whiteLightBrightness>
<irLightBrightness>100</irLightBrightness>
<EventIntelligenceModeCfg>
<brightnessRegulatMode>auto</brightnessRegulatMode>
<whiteLightBrightness>100</whiteLightBrightness>
<irLightBrightness>100</irLightBrightness>
<associatedVMDHuman>true</associatedVMDHuman>
</EventIntelligenceModeCfg>
</SupplementLight>
`

func TestXMLRoundTripPatchAndEscaping(t *testing.T) {
	doc, err := ParseXML([]byte(sampleSupplementLight))
	if err != nil {
		t.Fatalf("ParseXML: %v", err)
	}

	if !doc.Has("EventIntelligenceModeCfg/associatedVMDHuman") {
		t.Fatalf("expected Has=true for nested element")
	}
	if changed := doc.Set("supplementLightMode", "eventIntelligence"); changed {
		t.Fatalf("expected no-op Set to return changed=false")
	}
	if changed := doc.Set("supplementLightMode", "irLight"); !changed {
		t.Fatalf("expected Set to return changed=true")
	}
	// Verify XML special chars are escaped cleanly.
	doc.Set("customLabel", `Front & <Door> "1"`)

	out, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, `<SupplementLight version="2.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">`) {
		t.Fatalf("root attributes mangled:\n%s", s)
	}
	if strings.Count(s, "xmlns=") != 1 {
		t.Fatalf("expected exactly 1 xmlns attribute, got:\n%s", s)
	}
	if !strings.Contains(s, `<customLabel>Front &amp; &lt;Door&gt; &#34;1&#34;</customLabel>`) {
		t.Fatalf("escaping failed:\n%s", s)
	}
	reparsed, err := ParseXML(out)
	if err != nil {
		t.Fatalf("re-parse marshaled XML: %v", err)
	}
	if v, _ := reparsed.Get("customLabel"); v != `Front & <Door> "1"` {
		t.Fatalf("escaped value round-trip mismatch: %q", v)
	}
	if !reparsed.Delete("EventIntelligenceModeCfg/associatedVMDHuman") {
		t.Fatalf("expected Delete to return true for existing element")
	}
	if reparsed.Has("EventIntelligenceModeCfg/associatedVMDHuman") {
		t.Fatalf("expected deleted element to be absent")
	}
	if reparsed.Delete("EventIntelligenceModeCfg/associatedVMDHuman") {
		t.Fatalf("expected second Delete to return false")
	}
}

func TestSessionLoginV2AndRebootWarning(t *testing.T) {
	const (
		wantUser  = "admin"
		wantPass  = "s3cr3t!"
		sessionID = "sid12345"
		challenge = "chal9876"
		salt      = "salt5432"
		wantTag   = "tag-xyz"
		wantCook  = "WebSession_abc=cookieval"
	)

	wantHash := encodeSessionPassword(wantUser, wantPass, salt, challenge, 100, true)
	stored := sampleSupplementLight
	var loginCalls atomic.Int32
	var putCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ISAPI/Security/sessionLogin/capabilities":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>
<SessionLoginCap version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<sessionID>`+sessionID+`</sessionID>
<challenge>`+challenge+`</challenge>
<iterations>100</iterations>
<isIrreversible>true</isIrreversible>
<salt>`+salt+`</salt>
<isSessionIDValidLongTerm>false</isSessionIDValidLongTerm>
<isSupportSessionTag>true</isSupportSessionTag>
<sessionIDVersion>2</sessionIDVersion>
</SessionLoginCap>`)
			return

		case "/ISAPI/Security/sessionLogin":
			loginCalls.Add(1)
			b, _ := io.ReadAll(r.Body)
			doc, err := ParseXML(b)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			u, _ := doc.Get("userName")
			p, _ := doc.Get("password")
			if u != wantUser || p != wantHash {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `<SessionLogin><statusValue>401</statusValue><retryLoginTime>4</retryLoginTime></SessionLogin>`)
				return
			}
			w.Header().Set("Set-Cookie", wantCook+"; Path=/; HttpOnly")
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<SessionLogin version="1.0"><statusValue>200</statusValue><sessionTag>`+wantTag+`</sessionTag></SessionLogin>`)
			return
		}

		if !strings.Contains(r.Header.Get("Cookie"), wantCook) || r.Header.Get("SessionTag") != wantTag {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, stored)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			stored = string(b)
			putCalls.Add(1)
			w.Header().Set("Content-Type", "application/xml")
			// Simulate statusCode=7 (rebootRequired)
			_, _ = io.WriteString(w, `<ResponseStatus version="1.0"><statusCode>7</statusCode><statusString>Reboot Required</statusString></ResponseStatus>`)
		}
	}))
	defer srv.Close()

	c, err := New(Config{
		BaseURL:  srv.URL,
		Username: wantUser,
		Password: wantPass,
		AuthMode: AuthAuto,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := context.Background()
	res, err := c.PatchXML(ctx, "/ISAPI/Image/channels/1/supplementLight", func(d *XMLNode) (bool, error) {
		return d.Set("supplementLightMode", "irLight"), nil
	})
	if err != nil {
		t.Fatalf("PatchXML: %v", err)
	}
	if !res.Changed || !res.RebootRequired {
		t.Fatalf("got Changed=%v RebootRequired=%v, want true/true", res.Changed, res.RebootRequired)
	}
	if loginCalls.Load() != 1 {
		t.Fatalf("loginCalls = %d, want 1", loginCalls.Load())
	}
	if putCalls.Load() != 1 {
		t.Fatalf("putCalls = %d, want 1", putCalls.Load())
	}

	// Second idempotent PatchXML must NOT re-login or PUT.
	res2, err := c.PatchXML(ctx, "/ISAPI/Image/channels/1/supplementLight", func(d *XMLNode) (bool, error) {
		return d.Set("supplementLightMode", "irLight"), nil
	})
	if err != nil {
		t.Fatalf("PatchXML #2: %v", err)
	}
	if res2.Changed || putCalls.Load() != 1 || loginCalls.Load() != 1 {
		t.Fatalf("expected idempotent no-op, got changed=%v puts=%d logins=%d", res2.Changed, putCalls.Load(), loginCalls.Load())
	}
}

func TestAuthCircuitBreakerPreventsLockout(t *testing.T) {
	var loginAttempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ISAPI/Security/sessionLogin/capabilities" {
			_, _ = io.WriteString(w, `<SessionLoginCap><sessionID>s</sessionID><challenge>c</challenge><iterations>10</iterations><isIrreversible>true</isIrreversible><salt>x</salt></SessionLoginCap>`)
			return
		}
		if r.URL.Path == "/ISAPI/Security/sessionLogin" {
			loginAttempts.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `<SessionLogin><statusValue>401</statusValue><retryLoginTime>6</retryLoginTime></SessionLogin>`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c, err := New(Config{
		BaseURL:  srv.URL,
		Username: "admin",
		Password: "wrong-password",
		AuthMode: AuthAuto,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Fire 10 concurrent GETs like OpenTofu's default parallelism=10.
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = c.GetXML(context.Background(), "/ISAPI/System/deviceInfo")
		}(i)
	}
	wg.Wait()

	if got := loginAttempts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 login attempt across 10 concurrent requests, got %d", got)
	}
	for i, e := range errs {
		if e == nil || !strings.Contains(e.Error(), "6 login attempts remaining") {
			t.Fatalf("err[%d] = %v, expected remaining-attempts error", i, e)
		}
	}
}

func TestDigestFallbackAndStaleNonceRetry(t *testing.T) {
	const (
		wantUser = "admin"
		wantPass = "digestpw"
		realm    = "hikrealm"
		opaque   = "op1"
	)

	var nonceSeq atomic.Int32
	nonceSeq.Store(1)
	var staleReturned atomic.Bool

	md5hex := func(s string) string {
		sum := md5.Sum([]byte(s))
		return hex.EncodeToString(sum[:])
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ISAPI/Security/sessionLogin/capabilities" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		curNonce := "nonce-" + string(rune('0'+nonceSeq.Load()))
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Digest ") {
			w.Header().Set("WWW-Authenticate", `Digest realm="`+realm+`", qop="auth", nonce="`+curNonce+`", opaque="`+opaque+`", algorithm="MD5", stale="FALSE"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Force a stale nonce once on a non-probe request.
		if r.URL.Path == "/ISAPI/System/time" && staleReturned.CompareAndSwap(false, true) {
			nonceSeq.Store(2)
			w.Header().Set("WWW-Authenticate", `Digest realm="`+realm+`", qop="auth", nonce="nonce-2", opaque="`+opaque+`", algorithm="MD5", stale="TRUE"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		p := parseDigestParams(auth[len("Digest "):])
		ha1 := md5hex(wantUser + ":" + realm + ":" + wantPass)
		ha2 := md5hex(r.Method + ":" + r.URL.RequestURI())
		wantResp := md5hex(ha1 + ":" + curNonce + ":" + p["nc"] + ":" + p["cnonce"] + ":" + p["qop"] + ":" + ha2)
		if p["response"] != wantResp || p["opaque"] != opaque {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, `<Time version="1.0"><timeMode>NTP</timeMode></Time>`)
	}))
	defer srv.Close()

	c, err := New(Config{
		BaseURL:  srv.URL,
		Username: wantUser,
		Password: wantPass,
		AuthMode: AuthAuto,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	doc, err := c.GetXML(context.Background(), "/ISAPI/System/time")
	if err != nil {
		t.Fatalf("GetXML after stale nonce: %v", err)
	}
	if v, _ := doc.Get("timeMode"); v != "NTP" {
		t.Fatalf("timeMode = %q, want NTP", v)
	}
	if !staleReturned.Load() {
		t.Fatalf("expected stale nonce retry path to be exercised")
	}
}
