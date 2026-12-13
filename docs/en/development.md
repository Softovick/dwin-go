# Development

## Layout

```
dwin/                    protocol, transport, client, values, discovery, screens
dwin/adv/                YAML compiler: records, display, touch, ICL, fonts, cfg, build,
                         image, charts, disk, preview
spec/widgets.json        field tables for all 28+13 controls (embedded with //go:embed)
cmd/dwin/                CLI: build, push, disk, info, read, write, page, events, upload
cmd/dwin-demo/           packaged demo runtime (UART, ui.json, lang.json)
demo/                    standalone project, assets, build helper
examples/                small programs for each feature
docs/                    technical documentation, English and Russian
```

## Commands

```sh
go test ./...
go vet ./...
go build ./...
go run ./cmd/dwin build demo/project.yaml out
go run ./cmd/dwin disk  out/DWIN_SET out/firmware.img --size 64
go run ./cmd/dwin push  demo/project.yaml -port COM3
go run demo/build.go --image
go run ./cmd/dwin-demo --lang-file out/lang.json --ui-file out/ui.json --port COM3
```

## Adding or changing a widget

1. Update `spec/widgets.json` (offsets, length, kind).
2. Add a friendly alias or a computed field in `dwin/adv/record.go` if needed.
3. Add a test that checks the record length and the interesting bytes.
4. Rebuild the demo and verify on hardware.

All three implementations share the same `widgets.json` schema, so a new control is added
once and ported mechanically. The file is compiled into the binary by `spec/spec.go`.

## Byte-exactness

`display.go` / `touch.go` contain the hand-written constructors used by the demo. The
generic packer in `record.go` reads the same tables; `spec_test.go` keeps the two paths
byte-identical for the common widgets. The Python and Rust ports are expected to produce
the same `13.bin`, `14.bin`, `22.bin`, `T5LCFG.CFG` and font libraries; only the JPEG
encoder and TTF rasteriser may differ (any valid baseline JPEG / cell-exact glyph is
accepted).

## Hardware

The reference panel is a 320×480 T5L1 with `GUI V65 / OS V22`, running a 480×320 canvas
with `direction: 90`, on `COM3`/`/dev/ttyUSB0` at 115200. Measured quirks are listed in
`hardware.md` and in the protocol document. Keep the update notice page test on real
hardware: a panel without a visible progress screen is a bug.
