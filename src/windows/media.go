package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const referenceGoHash = "B2CD4A39E987E8285EFA08AE3EBF990A26FCD42B16C49EE5CC3F3B9CC372B36F"

type mediaServer struct {
	URL, Authorization string
	process            *exec.Cmd
	done               chan error
	release            func()
	once               sync.Once
}

func freePort(host string) (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
func localCandidates(host string, port int) []string {
	out := []string{net.JoinHostPort("127.0.0.1", fmt.Sprint(port))}
	if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
		if !ip.IsUnspecified() {
			out = append(out, net.JoinHostPort(ip.String(), fmt.Sprint(port)))
		} else if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, addr := range addrs {
				if ipnet, ok := addr.(*net.IPNet); ok && ipnet.IP.To4() != nil && ipnet.IP.IsPrivate() {
					out = append(out, net.JoinHostPort(ipnet.IP.String(), fmt.Sprint(port)))
				}
			}
		}
	}
	return out
}
func startMedia(exe, dataDir, host string, mediaPort int, cameras []camera) (*mediaServer, error) {
	hash, err := fileHash(exe)
	if err != nil || hash != referenceGoHash {
		return nil, errors.New("go2rtc.exe ausente ou diferente da referencia aprovada")
	}
	apiPort, err := freePort("127.0.0.1")
	if err != nil {
		return nil, errors.New("nao foi possivel reservar porta interna")
	}
	if mediaPort == 0 {
		mediaPort, err = freePort(host)
		if err != nil {
			return nil, errors.New("porta de midia indisponivel")
		}
	} else {
		l, e := net.Listen("tcp", net.JoinHostPort(host, fmt.Sprint(mediaPort)))
		if e != nil {
			return nil, errors.New("porta de midia ocupada; nenhum outro programa foi encerrado")
		}
		_ = l.Close()
	}
	name, password := randomToken(), randomToken()
	cfg := map[string]any{
		"app":     map[string]any{"modules": []string{"api", "ws", "webrtc", "mp4", "dvrip"}},
		"api":     map[string]any{"listen": fmt.Sprintf("127.0.0.1:%d", apiPort), "username": name, "password": password, "local_auth": true, "allow_paths": []string{"/api/schemes", "/api/streams", "/api/ws"}},
		"rtsp":    map[string]any{"listen": ""},
		"webrtc":  map[string]any{"listen": net.JoinHostPort(host, fmt.Sprint(mediaPort)) + "/tcp", "candidates": localCandidates(host, mediaPort), "ice_servers": []any{}, "filters": map[string]any{"loopback": true, "networks": []string{"tcp4"}}},
		"streams": map[string]any{}, "log": map[string]any{"level": "disabled"},
	}
	dir, err := os.MkdirTemp(dataDir, ".media-*")
	if err != nil {
		return nil, errors.New("diretorio temporario privado indisponivel")
	}
	defer os.RemoveAll(dir)
	if err = securePath(dir, true); err != nil {
		return nil, errVault
	}
	file := filepath.Join(dir, "bootstrap.json")
	raw, _ := json.Marshal(cfg)
	if err = os.WriteFile(file, raw, 0600); err != nil {
		return nil, errVault
	}
	if err = securePath(file, false); err != nil {
		return nil, errVault
	}
	cmd := exec.Command(exe, "-c", file)
	prepareChild(cmd)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err = cmd.Start(); err != nil {
		return nil, errors.New("go2rtc.exe nao iniciou")
	}
	release, err := ownChild(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errors.New("falha ao proteger ciclo de vida do servidor de video")
	}
	media := &mediaServer{URL: fmt.Sprintf("http://127.0.0.1:%d", apiPort), Authorization: "Basic " + base64.StdEncoding.EncodeToString([]byte(name+":"+password)), process: cmd, done: make(chan error, 1), release: release}
	go func() { defer close(media.done); media.done <- cmd.Wait() }()
	failed := true
	defer func() {
		if failed {
			media.Close()
		}
	}()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	ready := false
	for i := 0; i < 60; i++ {
		var schemes []string
		if media.request(client, "GET", "/api/schemes", &schemes) == nil {
			for _, scheme := range schemes {
				if scheme == "dvrip" {
					ready = true
				}
			}
		}
		if ready {
			break
		}
		select {
		case <-media.done:
			return nil, errors.New("servidor de video encerrou durante inicializacao")
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		return nil, errors.New("API interna sem resposta; confira viewer.exe e go2rtc.exe no firewall local")
	}
	// The bootstrap had no camera URLs. Camera secrets only enter go2rtc memory.
	if err = os.Remove(file); err != nil {
		return nil, errors.New("nao foi possivel remover bootstrap privado")
	}
	for _, camera := range cameras {
		for _, sub := range []bool{false, true} {
			alias := camera.ID
			if sub {
				alias += "_SUB"
			}
			path := "/api/streams?name=" + url.QueryEscape(alias) + "&src=" + url.QueryEscape(sourceURI(camera, sub))
			if err = media.request(client, "PATCH", path, nil); err != nil {
				return nil, errors.New("falha ao cadastrar fonte privada em memoria")
			}
		}
	}
	failed = false
	return media, nil
}
func (m *mediaServer) request(client *http.Client, method, path string, result any) error {
	req, err := http.NewRequest(method, m.URL+path, nil)
	if err != nil {
		return errors.New("requisicao interna invalida")
	}
	req.Header.Set("Authorization", m.Authorization)
	reply, err := client.Do(req)
	if err != nil {
		return errors.New("conexao interna indisponivel")
	}
	defer reply.Body.Close()
	if reply.StatusCode != 200 {
		return errors.New("resposta interna recusada")
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(reply.Body, 1024*1024)).Decode(result)
	}
	return nil
}
func (m *mediaServer) Close() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		if m.process != nil && m.process.Process != nil {
			_ = m.process.Process.Kill()
		}
		if m.release != nil {
			m.release()
		}
		select {
		case <-m.done:
		case <-time.After(5 * time.Second):
		}
	})
}
func normalizedBind(address string) (string, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return "", errors.New("endereco de escuta invalido")
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified()) {
		return "", errors.New("use um IPv4 local ou de rede privada para o viewer")
	}
	return ip.String(), nil
}
