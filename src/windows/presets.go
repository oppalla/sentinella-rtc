package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type cameraPreset struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type presetSnapshot struct {
	Presets []cameraPreset
	At      time.Time
}

// Only parse the channel-zero list returned by Uart.PTZPreset. No guessed slots
// or unrelated configuration fields are exposed to the browser.
func parsePresets(raw []byte) ([]cameraPreset, error) {
	var reply map[string]json.RawMessage
	if json.Unmarshal(raw, &reply) != nil {
		return nil, errors.New("resposta de favoritos invalida")
	}
	value, ok := reply["Uart.PTZPreset"]
	if !ok {
		value, ok = reply["Uart.PTZPreset.[0]"]
	}
	if !ok {
		return nil, errors.New("camera nao forneceu lista de favoritos")
	}
	var items []json.RawMessage
	if json.Unmarshal(value, &items) != nil || string(value) == "null" {
		return nil, errors.New("formato de favoritos nao reconhecido")
	}
	if len(items) > 0 && len(items[0]) > 0 && items[0][0] == '[' {
		if json.Unmarshal(items[0], &items) != nil {
			return nil, errors.New("canal de favoritos invalido")
		}
	}
	if len(items) > 256 {
		return nil, errors.New("lista de favoritos excede limite")
	}
	result := make([]cameraPreset, 0, len(items))
	seen := map[int]bool{}
	for _, item := range items {
		var p struct {
			ID   *int   `json:"Id"`
			Name string `json:"PresetName"`
		}
		if string(item) == "null" {
			continue
		}
		if json.Unmarshal(item, &p) != nil {
			return nil, errors.New("identificador de favorito invalido")
		}
		if p.ID == nil {
			continue
		}
		if *p.ID < 0 || *p.ID > 255 {
			return nil, errors.New("identificador de favorito invalido")
		}
		if seen[*p.ID] {
			continue
		}
		seen[*p.ID] = true
		name := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, p.Name)
		name = strings.TrimSpace(name)
		chars := []rune(name)
		if len(chars) > 96 {
			name = string(chars[:96])
		}
		if name == "" {
			name = "Posicao " + strconv.Itoa(*p.ID)
		}
		result = append(result, cameraPreset{*p.ID, name})
	}
	return result, nil
}
func (d *dvrControl) presets() ([]cameraPreset, error) {
	const name = "Uart.PTZPreset"
	if err := d.request(1042, map[string]any{"Name": name, "SessionID": fmt.Sprintf("0x%08X", d.session)}); err != nil {
		var ce *controlError
		if !errors.As(err, &ce) || (ce.Ret != 102 && ce.Ret != 502 && ce.Ret != 607 && ce.Ret != 608) {
			return nil, err
		}
		if err = d.request(1042, map[string]any{"Name": name + ".[0]", "SessionID": fmt.Sprintf("0x%08X", d.session)}); err != nil {
			return nil, err
		}
	}
	return parsePresets(d.responseBody)
}
func (d *dvrControl) recallPreset(id int) error {
	if id < 0 || id > 255 {
		return errors.New("favorito invalido")
	}
	return d.request(1400, d.command("OPPTZControl", map[string]any{"Command": "GotoPreset", "Parameter": map[string]any{"Channel": 0, "Preset": id, "Step": 3, "Pattern": "Start", "Tour": 0, "MenuOpts": "Enter", "AUX": map[string]any{"Number": 0, "Status": "On"}}}))
}
func (a *application) waitPresetControl(ctx context.Context, id string) bool {
	deadline := time.NewTimer(750 * time.Millisecond)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		if a.reserveControl(id) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-tick.C:
		}
	}
}
func presetProblem(w http.ResponseWriter, err error) {
	text := "Nao foi possivel consultar os favoritos desta camera."
	var ce *controlError
	if errors.As(err, &ce) {
		text += fmt.Sprintf(" Etapa=%s; Ret=%d. Confira viewer.exe no firewall local (TCP34567).", ce.Stage, ce.Ret)
	}
	problem(w, 502, text)
}
func (a *application) rememberPresets(id string, p []cameraPreset) {
	a.presetsMu.Lock()
	a.presetCache[id] = presetSnapshot{Presets: p, At: time.Now()}
	a.presetsMu.Unlock()
}
func (a *application) listPresets(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	if _, s := a.auth.require(w, r); s == nil {
		return
	}
	q := r.URL.Query()
	c, ok := a.privateCameras[q.Get("camera")]
	if !ok || len(q["camera"]) != 1 || len(q) > 2 || (len(q) == 2 && (len(q["refresh"]) != 1 || q.Get("refresh") != "1")) {
		problem(w, 400, "Camera invalida.")
		return
	}
	if r.Header.Get("Origin") != "" && !sameOrigin(r) {
		problem(w, 403, "Origem recusada.")
		return
	}
	a.presetsMu.Lock()
	cache, found := a.presetCache[c.ID]
	a.presetsMu.Unlock()
	if found && q.Get("refresh") != "1" && time.Since(cache.At) < 15*time.Second {
		sendJSON(w, 200, map[string]any{"camera": c.ID, "presets": cache.Presets, "source": "camera"})
		return
	}
	if !a.waitPresetControl(r.Context(), c.ID) {
		problem(w, 409, "Encerre o PTZ ou microfone desta camera e tente novamente.")
		return
	}
	defer a.releaseControl(c.ID)
	d, err := dialControl(c)
	if err != nil {
		presetProblem(w, err)
		return
	}
	defer d.conn.Close()
	p, err := d.presets()
	if err != nil {
		presetProblem(w, err)
		return
	}
	a.rememberPresets(c.ID, p)
	sendJSON(w, 200, map[string]any{"camera": c.ID, "presets": p, "source": "camera"})
}
func (a *application) gotoPreset(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	_, s := a.auth.require(w, r)
	if s == nil {
		return
	}
	if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf)) != 1 {
		problem(w, 403, "Solicitacao recusada.")
		return
	}
	var input struct {
		Camera string `json:"camera"`
		ID     *int   `json:"id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	c, ok := a.privateCameras[input.Camera]
	if !ok || input.ID == nil || *input.ID < 0 || *input.ID > 255 || r.URL.RawQuery != "" {
		problem(w, 400, "Favorito invalido.")
		return
	}
	if !a.waitPresetControl(r.Context(), c.ID) {
		problem(w, 409, "Encerre o PTZ ou microfone desta camera e tente novamente.")
		return
	}
	defer a.releaseControl(c.ID)
	d, err := dialControl(c)
	if err != nil {
		presetProblem(w, err)
		return
	}
	defer d.conn.Close()
	// Re-read before moving: a client cannot invoke reserved/unknown slots or
	// retain authority to a favorite removed by the official app since listing.
	p, err := d.presets()
	if err != nil {
		presetProblem(w, err)
		return
	}
	a.rememberPresets(c.ID, p)
	exists := false
	for _, v := range p {
		if v.ID == *input.ID {
			exists = true
			break
		}
	}
	if !exists {
		problem(w, 404, "Favorito nao existe mais na camera. Atualize a lista.")
		return
	}
	if _, s := a.auth.lookup(r); s == nil || r.Context().Err() != nil {
		problem(w, 401, "Entre para continuar.")
		return
	}
	if err = d.recallPreset(*input.ID); err != nil {
		presetProblem(w, err)
		return
	}
	sendJSON(w, 200, map[string]any{"accepted": true, "camera": c.ID, "id": *input.ID})
}
