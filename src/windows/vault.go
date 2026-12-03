package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const version = "0.6.3"
const argonMemory = 19 * 1024
const maxVaultBytes = 1024 * 1024

var errVault = errors.New("nao foi possivel abrir o cofre deste usuario; confira a configuracao inicial")
var idPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,31}$`)

type passwordHash struct {
	Salt []byte `json:"salt"`
	Key  []byte `json:"key"`
}
type camera struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Prelogin bool   `json:"prelogin"`
}
type vault struct {
	Format  int          `json:"format"`
	Login   passwordHash `json:"login"`
	Cameras []camera     `json:"cameras"`
	CertPEM []byte       `json:"cert"`
	KeyPEM  []byte       `json:"key"`
}
type setupInput struct {
	Password string   `json:"viewerPassword"`
	Cameras  []camera `json:"cameras"`
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("fonte de aleatoriedade indisponivel")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func newPassword(password string) (passwordHash, error) {
	if utf8.RuneCountInString(password) < 12 || len(password) > 1024 {
		return passwordHash{}, errors.New("use uma senha do viewer com pelo menos 12 caracteres e no maximo 1024 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return passwordHash{}, errors.New("falha ao gerar salt")
	}
	return passwordHash{salt, argon2.IDKey([]byte(password), salt, 2, argonMemory, 1, 32)}, nil
}
func (h passwordHash) verify(password string) bool {
	if len(h.Salt) != 16 || len(h.Key) != 32 || len(password) > 1024 {
		return false
	}
	got := argon2.IDKey([]byte(password), h.Salt, 2, argonMemory, 1, 32)
	return subtle.ConstantTimeCompare(got, h.Key) == 1
}
func validateCameras(cameras []camera) error {
	if len(cameras) != 5 {
		return errors.New("configure as cinco cameras")
	}
	seen := map[string]bool{}
	for _, c := range cameras {
		if !idPattern.MatchString(c.ID) || strings.HasSuffix(c.ID, "_SUB") || seen[c.ID] || len(c.Name) < 1 || len(c.Name) > 80 {
			return errors.New("nome ou identificador de camera invalido")
		}
		seen[c.ID] = true
		ip := net.ParseIP(c.Host)
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || c.Port < 1 || c.Port > 65535 || strings.TrimSpace(c.User) == "" || len(c.User) > 256 || len(c.Password) > 1024 {
			return errors.New("dados de conexao da camera invalidos")
		}
	}
	return nil
}
func sourceURI(c camera, sub bool) string {
	q := url.Values{"channel": {"0"}, "subtype": {"0"}, "xm_assemble": {"1"}, "xm_keepalive": {"1"}, "xm_clock": {"mono"}}
	if sub {
		q.Set("subtype", "1")
	}
	if c.Prelogin {
		q.Set("xm", "1")
	}
	u := url.URL{Scheme: "dvrip", User: url.UserPassword(c.User, c.Password), Host: net.JoinHostPort(c.Host, fmt.Sprint(c.Port)), RawQuery: q.Encode()}
	return u.String()
}
func defaultDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		dir = os.Getenv("LOCALAPPDATA")
	}
	if err != nil || dir == "" {
		return "", errors.New("diretorio privado do usuario indisponivel")
	}
	// Reuse the existing encrypted vault read-only; never migrate plaintext.
	legacy := filepath.Join(dir, "Go2rtcViewer", "0.2")
	if info, e := os.Stat(vaultPath(legacy)); e == nil && info.Mode().IsRegular() {
		return legacy, nil
	}
	legacy3 := filepath.Join(dir, "Go2rtcViewer", "0.3")
	if info, e := os.Stat(vaultPath(legacy3)); e == nil && info.Mode().IsRegular() {
		return legacy3, nil
	}
	legacy4 := filepath.Join(dir, "Go2rtcViewer", "0.4")
	if info, e := os.Stat(vaultPath(legacy4)); e == nil && info.Mode().IsRegular() {
		return legacy4, nil
	}
	legacy5 := filepath.Join(dir, "Go2rtcViewer", "0.5")
	if info, e := os.Stat(vaultPath(legacy5)); e == nil && info.Mode().IsRegular() {
		return legacy5, nil
	}
	return filepath.Join(dir, "Go2rtcViewer", "0.6"), nil
}
func vaultPath(dir string) string { return filepath.Join(dir, "vault.dpapi") }
func storeVault(dir string, v *vault) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errVault
	}
	if err := securePath(dir, true); err != nil {
		return errVault
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return errVault
	}
	protected, err := protectSecret(raw)
	for i := range raw {
		raw[i] = 0
	}
	if err != nil {
		return errVault
	}
	temp, err := os.CreateTemp(dir, ".vault-*")
	if err != nil {
		return errVault
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err = temp.Write(protected); err != nil {
		temp.Close()
		return errVault
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return errVault
	}
	if err = temp.Close(); err != nil {
		return errVault
	}
	if err = securePath(name, false); err != nil {
		return errVault
	}
	// Setup refuses an existing vault; do not replace a configured installation.
	if _, err = os.Lstat(vaultPath(dir)); !os.IsNotExist(err) {
		return errors.New("cofre ja existe; nenhuma configuracao foi substituida")
	}
	if err = os.Rename(name, vaultPath(dir)); err != nil {
		return errVault
	}
	return nil
}
func loadVault(dir string) (*vault, error) {
	file := vaultPath(dir)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxVaultBytes {
		return nil, errVault
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, errVault
	}
	clear, err := unprotectSecret(raw)
	if err != nil {
		return nil, errVault
	}
	defer func() {
		for i := range clear {
			clear[i] = 0
		}
	}()
	var v vault
	if err = json.Unmarshal(clear, &v); err != nil || v.Format != 1 || validateCameras(v.Cameras) != nil || len(v.Login.Salt) != 16 || len(v.Login.Key) != 32 {
		return nil, errVault
	}
	return &v, nil
}
func createVault(input setupInput) (*vault, error) {
	if err := validateCameras(input.Cameras); err != nil {
		return nil, err
	}
	hash, err := newPassword(input.Password)
	if err != nil {
		return nil, err
	}
	cert, key, err := newCertificate()
	if err != nil {
		return nil, errors.New("falha ao criar certificado local")
	}
	return &vault{1, hash, input.Cameras, cert, key}, nil
}
func readSetup(r io.Reader) (setupInput, error) {
	var input setupInput
	raw, err := io.ReadAll(io.LimitReader(r, maxVaultBytes+1))
	if err != nil || len(raw) > maxVaultBytes {
		return input, errors.New("entrada de configuracao invalida")
	}
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&input); err != nil {
		return setupInput{}, errors.New("JSON de configuracao invalido")
	}
	var extra any
	if err = dec.Decode(&extra); err != io.EOF {
		return setupInput{}, errors.New("entrada adicional recusada")
	}
	return input, nil
}
func newCertificate() ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				ips = append(ips, n.IP)
			}
		}
	}
	now := time.Now()
	tpl := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "GO2RTC VIEWER local"}, DNSNames: []string{"localhost"}, IPAddresses: ips, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), nil
}
func fileHash(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%X", sha256.Sum256(b)), nil
}
