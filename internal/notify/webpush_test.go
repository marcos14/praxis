package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of the appendix A of RFC 8291: with the key of the sender and the salt of the RFC, the
// message is exactly the one of the RFC.
func TestEncryptMatchesRFC8291(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(mustB64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if got := base64.RawURLEncoding.EncodeToString(as.PublicKey().Bytes()); got != "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" {
		t.Fatalf("public key of the sender %s", got)
	}
	s := Subscription{P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"}
	out, err := encrypt([]byte("When I grow up, I want to be a watermelon"), s, as, mustB64(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := base64.RawURLEncoding.EncodeToString(out); got != want {
		t.Fatalf("message\n got %s\nwant %s", got, want)
	}
	// And the device of the RFC reads it.
	text, err := decryptAsDevice(t, out, mustB64(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"), mustB64(t, s.Auth))
	if err != nil || string(text) != "When I grow up, I want to be a watermelon" {
		t.Fatalf("device read %q, %v", text, err)
	}
}

// decryptAsDevice is the side of the browser (RFC 8291, section 3), written apart from encrypt.
func decryptAsDevice(t *testing.T, msg, uaPrivate, auth []byte) ([]byte, error) {
	t.Helper()
	if len(msg) < 21 {
		return nil, errors.New("short")
	}
	salt, rs, idlen := msg[:16], binary.BigEndian.Uint32(msg[16:20]), int(msg[20])
	if rs != 4096 || idlen != 65 {
		return nil, errors.New("header")
	}
	asPub, body := msg[21:21+idlen], msg[21+idlen:]
	ua, err := ecdh.P256().NewPrivateKey(uaPrivate)
	if err != nil {
		return nil, err
	}
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		return nil, err
	}
	secret, err := ua.ECDH(as)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Key(sha256.New, secret, auth, "WebPush: info\x00"+string(ua.PublicKey().Bytes())+string(asPub), 32)
	if err != nil {
		return nil, err
	}
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, err
	}
	i := bytes.LastIndexByte(plain, 2)
	if i < 0 || len(bytes.Trim(plain[i+1:], "\x00")) > 0 {
		return nil, errors.New("no delimiter of the last record")
	}
	return plain[:i], nil
}

// testDevice is a device with keys of its own, as a browser makes them.
type testDevice struct {
	priv *ecdh.PrivateKey
	auth []byte
}

func newTestDevice(t *testing.T) testDevice {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return testDevice{k, auth}
}

func (d testDevice) sub(endpoint string) Subscription {
	return Subscription{Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(d.priv.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(d.auth)}
}

// Every message is new (key and salt) and the device reads it back.
func TestEncryptRoundTrip(t *testing.T) {
	dev := newTestDevice(t)
	s := dev.sub("https://fcm.googleapis.com/fcm/send/abc")
	a, err := Encrypt([]byte(`{"title":"Praxis"}`), s)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Encrypt([]byte(`{"title":"Praxis"}`), s)
	if bytes.Equal(a, b) {
		t.Fatal("two messages equal: the key and the salt must be new each time")
	}
	text, err := decryptAsDevice(t, a, dev.priv.Bytes(), dev.auth)
	if err != nil || string(text) != `{"title":"Praxis"}` {
		t.Fatalf("read %q, %v", text, err)
	}
	if _, err := Encrypt(bytes.Repeat([]byte("x"), maxPayload+1), s); err == nil {
		t.Fatal("a message too big must be refused")
	}
	for _, bad := range []Subscription{{P256dh: "abc", Auth: s.Auth}, {P256dh: s.P256dh, Auth: "abc"}, {P256dh: base64.RawURLEncoding.EncodeToString(make([]byte, 65)), Auth: s.Auth}} {
		if bad.CheckKeys() == nil {
			t.Fatalf("keys %+v accepted", bad)
		}
	}
}

// The JWT of VAPID is ES256 over the origin of the endpoint, with the subject and an expiry, and
// verifies with the public key the header carries.
func TestVAPIDHeaderVerifies(t *testing.T) {
	v, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}
	v.Subject = "mailto:avisos@exemplo.test"
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	h, err := v.Header("https://fcm.googleapis.com/fcm/send/abc?x=1", now)
	if err != nil {
		t.Fatal(err)
	}
	var token, key string
	for _, part := range strings.Split(strings.TrimPrefix(h, "vapid "), ", ") {
		switch {
		case strings.HasPrefix(part, "t="):
			token = part[2:]
		case strings.HasPrefix(part, "k="):
			key = part[2:]
		}
	}
	if key != v.PublicKey() {
		t.Fatal("k= is not the public key")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q", token)
	}
	var head, claims map[string]any
	json.Unmarshal(mustB64(t, parts[0]), &head)
	json.Unmarshal(mustB64(t, parts[1]), &claims)
	if head["alg"] != "ES256" || head["typ"] != "JWT" {
		t.Fatalf("head %v", head)
	}
	if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] != "mailto:avisos@exemplo.test" || int64(claims["exp"].(float64)) != now.Add(12*time.Hour).Unix() {
		t.Fatalf("claims %v", claims)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), mustB64(t, key))
	if err != nil {
		t.Fatal(err)
	}
	sig := mustB64(t, parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature does not verify with the public key")
	}
	// The key read back from the vault is the same key.
	enc, _ := v.encoded()
	again, err := ParseVAPID(enc)
	if err != nil || again.PublicKey() != v.PublicKey() {
		t.Fatalf("key read back: %v", err)
	}
}

// memVault is a vault in memory.
type memVault map[string]string

func (m memVault) Get(id string) (string, error) {
	v, ok := m[id]
	if !ok {
		return "", sql.ErrNoRows
	}
	return v, nil
}
func (m memVault) Put(id, v string) (string, error) { m[id] = v; return id, nil }
func (m memVault) Delete(id string) error           { delete(m, id); return nil }

// The key is made on the first start, kept, and never made again by itself.
func TestLoadVAPIDOnceAndNeverAgain(t *testing.T) {
	vault := memVault{}
	a, err := LoadVAPID(vault)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadVAPID(vault)
	if err != nil || b.PublicKey() != a.PublicKey() {
		t.Fatalf("second start made another key: %v", err)
	}
	vault[vapidSecret] = "não é uma chave"
	if _, err := LoadVAPID(vault); err == nil {
		t.Fatal("an unreadable key must be an error, never replaced")
	}
	if vault[vapidSecret] != "não é uma chave" {
		t.Fatal("the unreadable key was replaced")
	}
}

// Only https and only the push services known (or added by PRAXIS_PUSH_HOSTS).
func TestValidateEndpoint(t *testing.T) {
	hosts := PushHosts("push.exemplo.test, 127.0.0.1")
	ok := []string{
		"https://fcm.googleapis.com/fcm/send/abc", "https://android.googleapis.com/gcm/send/abc", "https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://web.push.apple.com/QGx", "https://wns2-par02p.notify.windows.com/w/?token=abc", "https://push.exemplo.test/x", "https://127.0.0.1:8443/x",
	}
	for _, u := range ok {
		if err := ValidateEndpoint(u, hosts); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	bad := []string{
		"http://fcm.googleapis.com/fcm/send/abc", "https://fcm.googleapis.com.exemplo.test/x", "https://evilfcm.googleapis.com.test/x", "https://10.0.0.5/x",
		"https://localhost/x", "https://user@fcm.googleapis.com/x", "ftp://fcm.googleapis.com/x", " https://fcm.googleapis.com/x", "https://xfcm.googleapis.com/x",
	}
	for _, u := range bad {
		if err := ValidateEndpoint(u, hosts); err == nil {
			t.Errorf("%s accepted", u)
		} else if strings.Contains(err.Error(), u) {
			t.Errorf("the error repeats the address: %v", err)
		}
	}
	if ValidateEndpoint("https://127.0.0.1/x", DefaultPushHosts) == nil {
		t.Fatal("the default list must not take an internal address")
	}
}

// pushService is a fake push service: it reads what arrives as a device would.
type pushService struct {
	srv    *httptest.Server
	status func(n int) (int, http.Header)
	got    []received
}

type received struct {
	header http.Header
	body   []byte
}

func newPushService(t *testing.T) *pushService {
	p := &pushService{status: func(int) (int, http.Header) { return 201, nil }}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		b.ReadFrom(r.Body)
		p.got = append(p.got, received{r.Header.Clone(), b.Bytes()})
		code, h := p.status(len(p.got))
		for k, v := range h {
			w.Header()[k] = v
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *pushService) webPush(t *testing.T) WebPush {
	v, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}
	v.Subject = "https://praxis.exemplo.test"
	return WebPush{VAPID: v, Client: p.srv.Client(), Hosts: PushHosts("127.0.0.1")}
}

// 201 delivers, with the headers of RFC 8030 and 8292; 404 and 410 say the device is gone; 429 says
// how long to wait, bounded; other answers are errors in words, without the address.
func TestSendAnswers(t *testing.T) {
	p := newPushService(t)
	w := p.webPush(t)
	dev := newTestDevice(t)
	s := dev.sub(p.srv.URL + "/push/secret-token")
	r := w.Send(context.Background(), s, []byte(`{"title":"Praxis"}`), SendOptions{TTL: 3600, Urgency: "high", Topic: "abc"})
	if r.Err != nil || r.Status != 201 {
		t.Fatalf("send: %+v", r)
	}
	h := p.got[0].header
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") != "3600" || h.Get("Urgency") != "high" || h.Get("Topic") != "abc" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") {
		t.Fatalf("headers %v", h)
	}
	if text, err := decryptAsDevice(t, p.got[0].body, dev.priv.Bytes(), dev.auth); err != nil || string(text) != `{"title":"Praxis"}` {
		t.Fatalf("device read %q, %v", text, err)
	}
	for code, gone := range map[int]bool{404: true, 410: true, 500: false, 400: false, 403: false} {
		p.status = func(int) (int, http.Header) { return code, nil }
		r := w.Send(context.Background(), s, []byte("x"), SendOptions{})
		if r.Gone != gone || r.Err == nil {
			t.Fatalf("%d: %+v", code, r)
		}
		if strings.Contains(r.Err.Error(), "secret-token") || strings.Contains(r.Err.Error(), p.srv.URL) {
			t.Fatalf("%d: the error repeats the address: %v", code, r.Err)
		}
	}
	p.status = func(int) (int, http.Header) { return 429, http.Header{"Retry-After": {"120"}} }
	if r := w.Send(context.Background(), s, []byte("x"), SendOptions{}); r.RetryAfter != 2*time.Minute || r.Err == nil {
		t.Fatalf("429: %+v", r)
	}
	p.status = func(int) (int, http.Header) { return 429, http.Header{"Retry-After": {"999999"}} }
	if r := w.Send(context.Background(), s, []byte("x"), SendOptions{}); r.RetryAfter != maxRetryAfter {
		t.Fatalf("429 bounded: %+v", r)
	}
	p.status = func(int) (int, http.Header) { return 302, http.Header{"Location": {"https://10.0.0.5/"}} }
	if r := w.Send(context.Background(), s, []byte("x"), SendOptions{}); r.Err == nil {
		t.Fatalf("a redirect must not be followed: %+v", r)
	}
	n := len(p.got)
	s.Endpoint = "https://10.0.0.5/push"
	if r := w.Send(context.Background(), s, []byte("x"), SendOptions{}); r.Err == nil || len(p.got) != n {
		t.Fatalf("an address out of the list must not be called: %+v", r)
	}
}
