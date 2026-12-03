// Command jarvis-orb is a TECHO5 add-on: the JARVIS galaxy-orb face for the living room Echo Show.
//
// Its page shows the rotating web orb beside a clock, with three shortcuts (today's agenda, the grocery
// list, voice help). The orb follows what JARVIS is actually doing, read from the PC's TECHO5 bridge
// (GET /jarvis/status): dim blue at idle, lit while listening, ember pulses while thinking, blue pulses
// while speaking, green with a sweeping scan line while he looks through the camera. While JARVIS is busy, a small card over the clock says so.
//
// Frames are pre-rendered (cmd/render) and put on the device once; animating is a scene.patch of the
// orb's image name, at 5 frames a second, well under the page's 10.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

//go:embed frames/*.png
var frameFiles embed.FS

const (
	defaultBridge = "" // set on the setup page; nothing is contacted until then
	frames        = 8
	tick          = 200 * time.Millisecond
	poll          = 500 * time.Millisecond
	decodeGrace   = 15 * time.Second // the device decodes 8 images at once, then 2 a second
)

var states = []string{"idle", "listening", "thinking", "speaking", "looking"}

var statusWords = map[string]string{
	"idle": "", "listening": "Listening…", "thinking": "Thinking…", "speaking": "Speaking", "looking": "Looking…",
}

type status struct {
	State string `json:"state"`
	Clock string `json:"clock"`
	Date  string `json:"date"`
}

type face struct {
	c      *api.Client
	http   *http.Client
	mu     sync.Mutex
	bridge string

	shown    bool
	panel    string // "" for the clock view, else the shortcut being shown
	state    string
	online   bool
	clock    string
	date     string
	frame    int
	readyAt  time.Time
	cardFor  string
	awake    string
	awakeSet time.Time
}

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	c, err := api.Dial(ctx, "")
	if err != nil {
		return err
	}
	defer c.Close()
	f := &face{c: c, http: &http.Client{Timeout: 3 * time.Second}, bridge: defaultBridge, state: "idle", online: defaultBridge != ""}
	f.applySettings(c.Welcome().Settings)
	screen := c.WatchScreen()

	if err := f.putFrames(ctx); err != nil {
		return err
	}
	if err := c.SetScene(ctx, api.OnPage, f.page()); err != nil {
		return fmt.Errorf("page: %w", err)
	}
	log.Printf("JARVIS orb ready, bridge %s", f.bridge)

	statuses := make(chan *status, 1)
	go f.pollBridge(ctx, statuses)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.Done():
			return c.Err()
		case ev, ok := <-screen:
			if !ok {
				return c.Err()
			}
			f.screenEvent(ctx, ev)
		case ev := <-c.Events():
			f.event(ctx, ev)
		case st := <-statuses:
			f.update(ctx, st)
		case <-ticker.C:
			f.animate(ctx)
		}
	}
}

func (f *face) applySettings(values map[string]any) {
	if b, ok := values["bridge"].(string); ok && strings.TrimSpace(b) != "" {
		f.bridge = strings.TrimRight(strings.TrimSpace(b), "/")
	} else {
		f.bridge = defaultBridge
	}
}

// putFrames puts every frame, idle first so the face can turn while the rest are decoded.
func (f *face) putFrames(ctx context.Context) error {
	for _, st := range states {
		for k := 0; k < frames; k++ {
			name := frameName(st, k)
			b, err := frameFiles.ReadFile("frames/" + name + ".png")
			if err != nil {
				return err
			}
			if _, err := f.c.PutImage(ctx, name, b); err != nil {
				return fmt.Errorf("image %s: %w", name, err)
			}
			time.Sleep(60 * time.Millisecond) // stay well inside 20 requests a second
		}
	}
	f.readyAt = time.Now().Add(decodeGrace)
	return nil
}

func frameName(state string, k int) string { return fmt.Sprintf("%s_%d", state, k%frames) }

func (f *face) page() api.Block {
	orb := api.ImageNamed(frameName("idle", 0))
	orb.ID, orb.Weight = "orb", 5
	side := f.side()
	side.Weight = 4
	root := api.Row(orb, side)
	root.Spacing = "large"
	return root
}

func (f *face) side() api.Block {
	var side api.Block
	if f.panel == "" {
		clock := api.Text(f.clockText())
		clock.ID, clock.Size, clock.Align, clock.Bold = "clock", api.SizeHuge, "center", true
		date := api.Text(f.dateText())
		date.ID, date.Align = "date", "center"
		side = api.Column(clock, date, f.statusBlock(), api.Spacer(),
			api.Button("agenda", "Today's agenda", "mdi:calendar-today"),
			api.Button("groceries", "Grocery list", "mdi:cart-outline"),
			api.Button("help", "Voice help", "mdi:microphone-message"))
		side.Spacing = "small"
	} else {
		title := api.Title(panelTitles[f.panel])
		body := api.Text(f.fetchPanel(f.panel))
		body.MaxLines = 8
		side = api.Column(title, body, f.statusBlock(), api.Spacer(), api.Button("close", "Back", "mdi:arrow-left"))
	}
	side.ID = "side"
	return side
}

var panelTitles = map[string]string{"agenda": "Today's agenda", "groceries": "Grocery list", "help": "Voice help"}

func (f *face) statusBlock() api.Block {
	words := statusWords[f.state]
	if !f.online {
		words = "JARVIS bridge offline"
		if f.bridge == "" {
			words = "Set the JARVIS bridge address in this add-on's settings"
		}
	}
	if words == "" {
		words = " "
	}
	b := api.Text(words)
	b.ID, b.Size, b.Align = "status", api.SizeSmall, "center"
	return b
}

func (f *face) clockText() string {
	if f.online && f.clock != "" {
		return f.clock
	}
	return time.Now().Format("3:04 PM")
}

func (f *face) dateText() string {
	if f.online && f.date != "" {
		return f.date
	}
	now := time.Now()
	return fmt.Sprintf("%s, %s %d", now.Weekday(), now.Month(), now.Day())
}

func (f *face) pollBridge(ctx context.Context, out chan<- *status) {
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		st, err := f.fetchStatus(ctx)
		if err != nil {
			st = nil
		}
		select {
		case out <- st:
		case <-ctx.Done():
			return
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}

func (f *face) getJSON(ctx context.Context, path string, v any) error {
	f.mu.Lock()
	base := f.bridge
	f.mu.Unlock()
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return errors.New("no JARVIS bridge address set")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	resp, err := f.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bridge answered %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(v)
}

func (f *face) fetchStatus(ctx context.Context) (*status, error) {
	var st status
	if err := f.getJSON(ctx, "/jarvis/status", &st); err != nil {
		return nil, err
	}
	if _, ok := statusWords[st.State]; !ok {
		return nil, fmt.Errorf("unknown state %q", st.State)
	}
	return &st, nil
}

func (f *face) fetchPanel(name string) string {
	var out struct {
		Text string `json:"text"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := f.getJSON(ctx, "/jarvis/panel/"+name, &out); err != nil || out.Text == "" {
		return "JARVIS isn't reachable right now."
	}
	if r := []rune(out.Text); len(r) > 900 {
		return string(r[:900]) + "…"
	}
	return out.Text
}

// update takes a status from the bridge (nil when it could not be read).
func (f *face) update(ctx context.Context, st *status) {
	online, state := st != nil, "idle"
	if online {
		state = st.State
	}
	changedState := state != f.state || online != f.online
	f.online, f.state = online, state
	if online {
		if st.Clock != f.clock || st.Date != f.date {
			f.clock, f.date = st.Clock, st.Date
			if f.panel == "" {
				f.patch(ctx, "clock", f.textBlock("clock"))
				f.patch(ctx, "date", f.textBlock("date"))
			}
		}
	} else if f.panel == "" {
		f.patch(ctx, "clock", f.textBlock("clock"))
	}
	if changedState {
		f.patch(ctx, "status", f.statusBlock())
		f.card(ctx)
	}
}

func (f *face) textBlock(id string) api.Block {
	if id == "clock" {
		b := api.Text(f.clockText())
		b.Size, b.Align, b.Bold = api.SizeHuge, "center", true
		return b
	}
	b := api.Text(f.dateText())
	b.Align = "center"
	return b
}

func (f *face) patch(ctx context.Context, id string, b api.Block) {
	b.ID = id
	if err := f.c.PatchScene(ctx, api.OnPage, id, b); err != nil {
		log.Printf("patch %s: %v", id, err)
	}
}

// card puts a small activity card over the clock while JARVIS is busy, and takes it away at idle.
func (f *face) card(ctx context.Context) {
	want := ""
	if f.online && f.state != "idle" {
		want = f.state
	}
	if want == f.cardFor {
		return
	}
	f.cardFor = want
	if want == "" {
		if err := f.c.ClearCard(ctx); err != nil {
			log.Printf("card: %v", err)
		}
		return
	}
	img := api.ImageNamed(frameName(want, 0))
	words := api.Text("JARVIS · " + strings.TrimSuffix(statusWords[want], "…"))
	words.Size = api.SizeTitle
	if err := f.c.SetScene(ctx, api.OnCard, api.Row(img, words)); err != nil {
		log.Printf("card: %v", err)
	}
}

func (f *face) animate(ctx context.Context) {
	if !f.shown {
		return
	}
	f.frame++
	state := f.state
	if time.Now().Before(f.readyAt) {
		state = "idle"
	}
	// Idle turns at half speed; activity at full.
	k := f.frame
	if state == "idle" {
		k = f.frame / 2
	}
	b := api.ImageNamed(frameName(state, k))
	b.Weight = 5
	f.patch(ctx, "orb", b)
	f.keepAwake(ctx)
}

// keepAwake holds the screen on while the face is in view; night mode and a closed cover still win.
func (f *face) keepAwake(ctx context.Context) {
	if !f.shown {
		return
	}
	if f.awake == "" {
		a, err := f.c.HoldAwake(ctx, 15*time.Minute)
		if err == nil {
			f.awake, f.awakeSet = a.Handle, time.Now()
		}
		return
	}
	if time.Since(f.awakeSet) > 5*time.Minute {
		if _, err := f.c.RenewAwake(ctx, f.awake, 15*time.Minute); err != nil {
			f.awake = ""
		} else {
			f.awakeSet = time.Now()
		}
	}
}

func (f *face) releaseAwake(ctx context.Context) {
	if f.awake != "" {
		_ = f.c.ReleaseAwake(ctx, f.awake)
		f.awake = ""
	}
}

func (f *face) showPanel(ctx context.Context, name string) {
	f.panel = name
	f.patch(ctx, "side", f.withWeight(f.side()))
}

func (f *face) withWeight(b api.Block) api.Block { b.Weight = 4; return b }

func (f *face) screenEvent(ctx context.Context, ev api.ScreenEvent) {
	switch ev.Event {
	case api.EventTouch:
		switch ev.Touch.ID {
		case "agenda", "groceries", "help":
			if ev.Touch.On == api.OnPage {
				f.showPanel(ctx, ev.Touch.ID)
			}
		case "close":
			f.showPanel(ctx, "")
		}
	case api.EventBack:
		if f.panel != "" {
			f.showPanel(ctx, "")
		} else {
			_ = f.c.CloseScreen(ctx)
		}
	case api.EventScreenState:
		if ev.State.On == api.OnPage {
			f.shown = ev.State.Shown
			if !f.shown {
				f.releaseAwake(ctx)
				if f.panel != "" {
					f.showPanel(ctx, "")
				}
			}
		}
	}
}

func (f *face) event(ctx context.Context, ev api.Event) {
	switch ev.Event {
	case api.EventSettings:
		var v api.Values
		if ev.Decode(&v) == nil {
			f.mu.Lock()
			f.applySettings(v.Values)
			f.mu.Unlock()
		}
	case api.EventSettingsTest:
		var t api.SettingsTest
		if ev.Decode(&t) != nil {
			return
		}
		probe := &face{http: f.http}
		probe.applySettings(t.Values)
		_, err := probe.fetchStatus(ctx)
		text := "JARVIS bridge answered."
		if err != nil {
			text = "Couldn't reach the JARVIS bridge at " + probe.bridge
		}
		_ = f.c.ReplyTest(ctx, t.Call, err == nil, text)
	}
}
