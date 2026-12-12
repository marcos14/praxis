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
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Web Push (decision 41, phase 1.5; docs/COORDENADOR.md 8.3): the message to a device is encrypted
// for it (RFC 8291, aes128gcm) and the controller signs who sends it (RFC 8292, VAPID: a JWT ES256).
// Only the standard library: crypto/ecdh for the agreement, crypto/hkdf for the keys, AES-128-GCM
// for the record and crypto/ecdsa for the signature.

// VAPID is the key of the controller toward the push services: the private one lives in the vault,
// the public one goes to the browsers (applicationServerKey). Subject is the contact the services
// may reach (mailto: or https:), never the e-mail of a person by default.
type VAPID struct {
	key     *ecdsa.PrivateKey
	public  []byte
	Subject string
}

// vapidSecret is the id of the private key in the vault.
const vapidSecret = "push_vapid"

// GenerateVAPID makes a new key.
func GenerateVAPID() (*VAPID, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return vapidOf(k)
}

func vapidOf(k *ecdsa.PrivateKey) (*VAPID, error) {
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &VAPID{key: k, public: pub}, nil
}

// ParseVAPID reads a key as the vault keeps it (the raw scalar in base64url).
func ParseVAPID(secret string) (*VAPID, error) {
	raw, err := b64(secret)
	if err != nil {
		return nil, errors.New("chave VAPID ilegível")
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, errors.New("chave VAPID ilegível")
	}
	return vapidOf(k)
}

// encoded is the private key as the vault keeps it.
func (v *VAPID) encoded() (string, error) {
	raw, err := v.key.Bytes()
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// PublicKey is the public key in base64url, as pushManager.subscribe and the header k= take it.
func (v *VAPID) PublicKey() string { return base64.RawURLEncoding.EncodeToString(v.public) }

// SecretStore is the part of the vault the keys of the push use.
type SecretStore interface {
	Get(id string) (string, error)
	Put(id, value string) (string, error)
	Delete(id string) error
}

// LoadVAPID reads the key of the installation from the vault, making it on the first start. A key
// that exists but does not read (a master key replaced) is an error: it is never made again by
// itself, because a new key makes every device registered stop receiving.
func LoadVAPID(vault SecretStore) (*VAPID, error) {
	secret, err := vault.Get(vapidSecret)
	switch {
	case err == nil && secret != "":
		return ParseVAPID(secret)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("chave VAPID do cofre ilegível: %w", err)
	}
	v, err := GenerateVAPID()
	if err != nil {
		return nil, err
	}
	enc, err := v.encoded()
	if err != nil {
		return nil, err
	}
	if _, err := vault.Put(vapidSecret, enc); err != nil {
		return nil, err
	}
	return v, nil
}

// Header is the Authorization of a request to the push service of endpoint: a JWT ES256 for the
// origin of the endpoint, valid for 12 hours, and the public key.
func (v *VAPID) Header(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "", errors.New("endereço do aparelho inválido")
	}
	head := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": v.Subject})
	input := head + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, v.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + input + "." + base64.RawURLEncoding.EncodeToString(sig) + ", k=" + v.PublicKey(), nil
}

// b64 reads base64url with or without padding (browsers send both), and plain base64 too.
func b64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

// Subscription is what a browser gives to receive the pushes: where to send (the endpoint, a
// secret: whoever has it sends to the device) and the keys of the device.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// CheckKeys accepts only the keys of a real subscription: a point of P-256 (65 bytes) and a secret
// of 16 bytes.
func (s Subscription) CheckKeys() error {
	pub, err := b64(s.P256dh)
	if err != nil {
		return errors.New("chave do aparelho (p256dh) ilegível")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("chave do aparelho (p256dh) inválida")
	}
	if auth, err := b64(s.Auth); err != nil || len(auth) != 16 {
		return errors.New("segredo do aparelho (auth) inválido")
	}
	return nil
}

// recordSize is the size of the record the header announces; a notification fits in one.
const recordSize = 4096

// maxPayload bounds the text before the encryption: the push services take about 4 KB.
const maxPayload = 3800

// Encrypt encrypts plaintext for the device (RFC 8291, aes128gcm): a new key and a new salt each
// time.
func Encrypt(plaintext []byte, s Subscription) ([]byte, error) {
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encrypt(plaintext, s, as, salt)
}

// encrypt is Encrypt with the key of the sender and the salt given (the tests use the ones of the
// RFC).
func encrypt(plaintext []byte, s Subscription, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plaintext) > maxPayload {
		return nil, errors.New("aviso grande demais para o aparelho")
	}
	if err := s.CheckKeys(); err != nil {
		return nil, err
	}
	uaRaw, _ := b64(s.P256dh)
	auth, _ := b64(s.Auth)
	ua, _ := ecdh.P256().NewPublicKey(uaRaw)
	secret, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	prkKey, err := hkdf.Extract(sha256.New, secret, auth)
	if err != nil {
		return nil, err
	}
	info := "WebPush: info\x00" + string(uaRaw) + string(asPub)
	ikm, err := hkdf.Expand(sha256.New, prkKey, info, 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record, the last one: the text, then the delimiter 2, without padding.
	record := append(append([]byte{}, plaintext...), 2)
	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(recordSize))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(gcm.Seal(nil, nonce, record, nil))
	return out.Bytes(), nil
}

// DefaultPushHosts are the push services of the browsers (Chrome and Android, Firefox, Safari and
// the iPhone, Edge on Windows). The controller only posts to a device whose endpoint is in one of
// them (or in PRAXIS_PUSH_HOSTS): the address comes from the browser of a person, and must never
// make the controller call an address of the internal network.
var DefaultPushHosts = []string{"fcm.googleapis.com", "android.googleapis.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com"}

// PushHosts are the hosts accepted: the default ones and the ones of PRAXIS_PUSH_HOSTS (separated
// by commas or spaces; a proxy of the network, or the fake service of a test).
func PushHosts(extra string) []string {
	out := append([]string{}, DefaultPushHosts...)
	for _, h := range strings.FieldsFunc(extra, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if h = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), ".")); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// ValidateEndpoint accepts only an https address of a known push service (hosts: the host or a
// subdomain of it), without user or fragment. The error never repeats the address.
func ValidateEndpoint(raw string, hosts []string) error {
	bad := errors.New("endereço de aviso recusado: o navegador deu um endereço que não é de um serviço de push conhecido (Google, Mozilla, Apple ou Microsoft) em https")
	if len(raw) > 2048 || strings.TrimSpace(raw) != raw {
		return bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Hostname() == "" {
		return bad
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return nil
		}
	}
	return bad
}

// SendOptions are the headers of one push: how long the service keeps it for an offline device
// (TTL; zero: deliver now or never), its urgency and its topic (a later push of the same topic
// replaces one the service still holds).
type SendOptions struct {
	TTL     int
	Urgency string
	Topic   string
}

// Result is the answer of the push service: delivered, gone (404 or 410: the subscription ended;
// the device is removed), or wait until RetryAfter (429). Err says any other failure in words,
// without the address of the device.
type Result struct {
	Status     int
	Gone       bool
	RetryAfter time.Duration
	Err        error
}

// maxRetryAfter bounds the wait a push service asks for.
const maxRetryAfter = time.Hour

// WebPush posts encrypted messages to the push services.
type WebPush struct {
	VAPID  *VAPID
	Client *http.Client // nil: PushClient(nil)
	Hosts  []string     // nil: DefaultPushHosts
	Now    func() time.Time
}

// PushClient is a client for the push services: a short deadline, no redirect followed and, when
// roots is given, those authorities only (PRAXIS_PUSH_CA_FILE: the authority of a proxy that opens
// the TLS of the network).
func PushClient(roots *x509.CertPool) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	if roots != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Send encrypts payload for the device and posts it. It never repeats the endpoint nor the keys.
func (w WebPush) Send(ctx context.Context, s Subscription, payload []byte, o SendOptions) Result {
	hosts := w.Hosts
	if hosts == nil {
		hosts = DefaultPushHosts
	}
	if err := ValidateEndpoint(s.Endpoint, hosts); err != nil {
		return Result{Err: err}
	}
	body, err := Encrypt(payload, s)
	if err != nil {
		return Result{Err: err}
	}
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	auth, err := w.VAPID.Header(s.Endpoint, now())
	if err != nil {
		return Result{Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Err: errors.New("endereço do aparelho inválido")}
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(max(o.TTL, 0)))
	req.Header.Set("Authorization", auth)
	if o.Urgency != "" {
		req.Header.Set("Urgency", o.Urgency)
	}
	if o.Topic != "" {
		req.Header.Set("Topic", o.Topic)
	}
	client := PushClient(nil)
	if w.Client != nil {
		// Whatever client is given, a redirect is never followed: it could lead to an internal address.
		c := *w.Client
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &c
	}
	resp, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return Result{Err: errors.New("o serviço de avisos não respondeu a tempo")}
		case errors.Is(err, context.Canceled):
			return Result{Err: errors.New("envio cancelado")}
		}
		// *url.Error repeats the address of the device: none of it goes out.
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return Result{Err: errors.New("o serviço de avisos não respondeu a tempo")}
		}
		return Result{Err: errors.New("sem conexão com o serviço de avisos")}
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	r := Result{Status: resp.StatusCode}
	switch {
	case resp.StatusCode/100 == 2:
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		r.Gone, r.Err = true, errors.New("o aparelho deixou de aceitar avisos (assinatura encerrada no navegador)")
	case resp.StatusCode == http.StatusTooManyRequests:
		r.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), now())
		r.Err = fmt.Errorf("o serviço de avisos pediu para esperar %s", waitWords(r.RetryAfter))
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		r.Err = fmt.Errorf("o serviço de avisos recusou a chave do Praxis (%d); remova o aparelho e ative de novo", resp.StatusCode)
	case resp.StatusCode == http.StatusRequestEntityTooLarge:
		r.Err = errors.New("o serviço de avisos recusou um aviso grande demais (413)")
	case resp.StatusCode/100 == 3:
		r.Err = fmt.Errorf("o serviço de avisos respondeu com um redirecionamento (%d), que não é seguido", resp.StatusCode)
	case resp.StatusCode/100 == 5:
		r.Err = fmt.Errorf("o serviço de avisos está indisponível (%d)", resp.StatusCode)
	default:
		r.Err = fmt.Errorf("o serviço de avisos recusou o envio (%d)", resp.StatusCode)
	}
	return r
}

// retryAfter reads Retry-After (seconds or a date), from one second to maxRetryAfter; a minute when
// missing or unreadable.
func retryAfter(v string, now time.Time) time.Duration {
	d := time.Minute
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		d = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	}
	return min(max(d, time.Second), maxRetryAfter)
}

func waitWords(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return fmt.Sprintf("%d min", int((d+time.Minute-1)/time.Minute))
}
