package main

import (
	"net/http"
	"os"
	"testing"
	"time"
)

func TestRealGo2rtcPrivateBootstrapAndMemorySources(t *testing.T) {
	exe := os.Getenv("VIEWER_GO2RTC_EXE")
	if exe == "" {
		t.Skip("set VIEWER_GO2RTC_EXE for pinned binary integration")
	}
	v, _ := testVault(t)
	dir := t.TempDir()
	media, err := startMedia(exe, dir, "127.0.0.1", 0, v.Cameras)
	if err != nil {
		t.Fatal("pinned go2rtc startup failed: " + err.Error())
	}
	defer media.Close()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	reply, err := client.Get(media.URL + "/api/streams")
	if err != nil {
		t.Fatal("private API test connection failed")
	}
	reply.Body.Close()
	if reply.StatusCode != 401 {
		t.Fatal("internal API accessible without temporary credential")
	}
	var streams map[string]any
	if err = media.request(client, "GET", "/api/streams", &streams); err != nil || len(streams) != 10 {
		t.Fatal("ten memory sources not registered")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("bootstrap file remained on disk")
	}
}
