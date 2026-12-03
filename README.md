# techo5-jarvis-orb

A [TECHO5](https://github.com/HuskerMinion/techo5) add-on for the Echo Show: an animated galaxy-web
orb face for a self-hosted voice assistant, beside a clock, with three shortcuts (Today's agenda,
Grocery list, Voice help).

The orb follows what the assistant is doing, read from a small HTTP "bridge" on your LAN:

| State | Orb |
| --- | --- |
| `idle` | dim blue, slow turn |
| `listening` | the web lights up |
| `thinking` | ember pulses run along the branches |
| `speaking` | the web pulses blue |
| `looking` | the web turns green and a scan line sweeps down it while JARVIS takes a camera still |

While the assistant is busy, a small card over the TECHO5 clock shows the state. The face itself is
a page under the drawer's **Add-ons** tab; it holds the screen awake only while it is in view.

Everything is drawn by TECHO5 from a scene (add-on API level 1, `screen1`). The orb is 32 pre-rendered
240×240 PNG frames (8 per state, seamless loops), embedded in the binary and put once with
`image.put`; animation is a `scene.patch` of the image name at 5 frames a second.

## Capabilities

- `screen`: the page and the clock card.
- `settings`: one field, the bridge address, with a Test button.
- `keepawake`: keeps the screen on only while the page is in view (night mode still wins).

No ports are opened. It runs as its own user, not root. It makes plain HTTP GET requests only to the
bridge address you enter, and stores nothing.

## The bridge

Set **JARVIS bridge address** (for example `http://192.168.1.50:8766`) on the add-on's card. The
bridge answers JSON:

- `GET /jarvis/status` → `{"state": "idle|listening|thinking|speaking|looking", "clock": "8:41 PM", "date": "Wednesday, December 2"}`
  (`clock` and `date` are optional; the device's clock is used without them). Polled twice a second.
- `GET /jarvis/panel/agenda`, `/jarvis/panel/groceries`, `/jarvis/panel/help` → `{"text": "…"}`, shown when a shortcut is tapped.

With no address, or a bridge that doesn't answer, the face still shows the idle orb and clock and
says so on its status line.

## Building

```
go run ./cmd/render frames        # redraw the orb frames (optional; they are committed)
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w" -o dist/jarvis-orb-arm .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/jarvis-orb-arm64 .
```

Tested against TECHO5 v1.6.55's `techo5-addon-fake` at `-size show5`: page, card, all four states,
shortcuts, back gesture, settings test, page hide/show and close, with every request accepted.
`mkcatalog -manifest addon.json` accepts the manifest.

## License

MIT.
