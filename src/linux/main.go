package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return errors.New("uso: sentinella-rtc setup | serve | check | export-cert | version")
	}
	if args[0] == "version" {
		fmt.Println("SENTINELLA RTC " + version)
		return nil
	}
	opts := flag.NewFlagSet("viewer", flag.ContinueOnError)
	opts.SetOutput(io.Discard)
	dirDefault, err := defaultDataDir()
	if err != nil {
		return err
	}
	dir := opts.String("data-dir", dirDefault, "")
	listen := opts.String("listen", "127.0.0.1:8444", "")
	mediaPort := opts.Int("media-port", 8558, "")
	ownExe, err := os.Executable()
	if err != nil {
		return errors.New("diretorio do programa indisponivel")
	}
	goPath := opts.String("go2rtc", filepath.Join(filepath.Dir(ownExe), engineName), "")
	mainSource := opts.String("main-source", defaultMainSource, "")
	lanCIDR := opts.String("lan-cidr", "", "")
	cameraID := opts.String("camera", "", "")
	if opts.Parse(args[1:]) != nil || opts.NArg() != 0 {
		return errors.New("opcoes invalidas")
	}
	tlsDir := tlsDirectory(*dir)
	if *mainSource != "dvrip" && *mainSource != "nvr-rtsp" {
		return errors.New("main-source invalido")
	}
	allowed, e := parseLANs(*lanCIDR)
	if e != nil {
		return e
	}
	switch args[0] {
	case "list-presets":
		v, e := loadVault(*dir)
		if e != nil {
			return e
		}
		out := []map[string]any{}
		found := *cameraID == ""
		for _, c := range v.Cameras {
			if *cameraID != "" && c.ID != *cameraID {
				continue
			}
			found = true
			row := map[string]any{"camera": c.ID, "readOnly": true}
			row["count"] = nil
			d, e := dialControl(c)
			if e == nil {
				var p []cameraPreset
				p, e = d.presets()
				d.conn.Close()
				if e == nil {
					row["presets"] = p
					row["count"] = len(p)
				}
			}
			if e != nil {
				row["error"] = e.Error()
				var ce *controlError
				if errors.As(e, &ce) {
					row["stage"] = ce.Stage
					row["ret"] = ce.Ret
					if ce.Cause != nil {
						row["detail"] = ce.Cause.Error()
					}
				}
			}
			out = append(out, row)
		}
		if !found {
			return errors.New("camera invalida")
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"version": version, "readOnly": true, "cameras": out})
	case "setup":
		if _, err = os.Lstat(vaultPath(*dir)); !os.IsNotExist(err) {
			return errors.New("cofre ja configurado; nenhuma configuracao foi alterada")
		}
		input, err := readSetup(os.Stdin)
		if err != nil {
			return err
		}
		v, err := createVault(input)
		input.Password = ""
		if err != nil {
			return err
		}
		if err = storeVault(*dir, v); err != nil {
			return err
		}
		fmt.Println("CONFIGURACAO_CONCLUIDA")
		return nil
	case "check":
		if _, err = loadVault(*dir); err != nil {
			return err
		}
		fmt.Println("COFRE_DISPONIVEL")
		return nil
	case "export-cert":
		host, e := normalizedBind(*listen)
		if e != nil {
			return e
		}
		bundle, e := prepareTLS(tlsDir, host)
		if e != nil {
			return e
		}
		_, e = os.Stdout.Write(bundle.Root)
		return e
	case "serve":
		if *mediaPort < 0 || *mediaPort > 65535 {
			return errors.New("porta de midia invalida")
		}
		v, err := loadVault(*dir)
		if err != nil {
			return err
		}
		host, err := normalizedBind(*listen)
		if err != nil {
			return err
		}
		_, port, _ := net.SplitHostPort(*listen)
		if defaultMainSource == "nvr-rtsp" && !net.ParseIP(host).IsLoopback() && len(allowed) == 0 {
			return errors.New("informe lan-cidr ao disponibilizar o viewer Linux na rede")
		}
		listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
		if err != nil {
			return errors.New("porta HTTPS ocupada ou indisponivel; nenhum outro programa foi encerrado")
		}
		defer listener.Close()
		bundle, err := prepareTLS(tlsDir, host)
		if err != nil {
			return err
		}
		cert, err := tls.X509KeyPair(bundle.Cert, bundle.Key)
		if err != nil {
			return errors.New("certificado local invalido")
		}
		for i := range v.Cameras {
			v.Cameras[i].MainFromNVR = *mainSource == "nvr-rtsp"
		}
		media, err := startMedia(*goPath, *dir, host, *mediaPort, v.Cameras)
		if err != nil {
			return err
		}
		defer media.Close()
		app := newApplication(v, media.URL)
		app.allowedNetworks = allowed
		app.rootCertificate = bundle.Root
		app.upstreamAuthorization = media.Authorization
		defer app.auth.close()
		server := &http.Server{Handler: app, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 * 1024, ErrorLog: log.New(io.Discard, "", 0), TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}
		ctx, cancel := signal.NotifyContext(context.Background(), terminationSignals()...)
		defer cancel()
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					app.auth.sweep()
				case <-ctx.Done():
					return
				}
			}
		}()
		go func() {
			select {
			case <-media.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		go func() {
			<-ctx.Done()
			stop, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			_ = server.Shutdown(stop)
		}()
		addr := listener.Addr().(*net.TCPAddr)
		browserHost := host
		if net.ParseIP(host).IsUnspecified() {
			browserHost = "127.0.0.1"
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"event": "ready", "url": fmt.Sprintf("https://%s:%d/", browserHost, addr.Port), "version": version, "pid": os.Getpid(), "mediaPid": media.process.Process.Pid, "certificateSHA256": certFingerprint(bundle.Root)})
		err = server.Serve(tls.NewListener(listener, server.TLSConfig))
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return errors.New("servidor HTTPS encerrou")
	default:
		return errors.New("comando desconhecido")
	}
}

func parseLANs(value string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	if value == "" {
		return nil, nil
	}
	for _, part := range strings.Split(value, ",") {
		ip, network, err := net.ParseCIDR(strings.TrimSpace(part))
		if err != nil || ip.To4() == nil {
			return nil, errors.New("lan-cidr deve indicar rede IPv4 privada")
		}
		bits, _ := network.Mask.Size()
		private := false
		for _, parent := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
			_, p, _ := net.ParseCIDR(parent)
			minimum, _ := p.Mask.Size()
			if bits >= minimum && p.Contains(network.IP) {
				private = true
			}
		}
		if !private {
			return nil, errors.New("lan-cidr deve ficar inteiramente em rede IPv4 privada")
		}
		out = append(out, network)
	}
	return out, nil
}
