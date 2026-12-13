# dwin-go

Go toolkit for **DWIN DGUS II / T5L** displays: serial protocol, a declarative firmware
compiler, fonts, images, charts, UART updates, FAT32 SD-card images and a demo runtime.
[Русская версия](README.ru.md).

[![CI](https://github.com/softovick/dwin-go/actions/workflows/ci.yml/badge.svg)](https://github.com/softovick/dwin-go/actions/workflows/ci.yml)

## What it does

| Area | Details |
|---|---|
| Protocol | Frames `5A A5`, commands `0x80–0x87`, optional CRC-16/MODBUS, typed VP access, auto-upload events, touch polling, curves, pages, RTC, backlight, flash |
| Firmware | YAML → `DWIN_SET/`: `13.bin`, `14.bin`, `22.bin`, `T5LCFG.CFG`, image and font libraries |
| Widgets | All 28 display and 13 touch control types from the T5L manual, every documented field; the tables in `spec/widgets.json` are embedded with `//go:embed` |
| Fonts | TTF → CP1251 8-bit and GB2312 libraries, baseline-aligned, cell-exact; prebuilt libraries supported |
| Images | PNG/JPEG → `DGUS_3` ICL, baseline JPEG, quality ladder, T5L1/T5L2 limits, icon shrinking |
| 256 KiB slot | Second background library (`background_icl2` / `background_split`), automatic split, runtime ICL switch |
| Charts | 8 real-time curve channels, bar charts through the basic-graphics widget |
| Boot splash | optional page 0 information screen; `ui.json` tells the host which page to show after UART connects |
| Updates | UART flash writer: frozen GUI, full `14.bin`, reboot, notice, keep_slots, notice redraw, rest with per-block progress; FAT32 `.img` for a manual SD-card update |
| Demo | Bilingual RU/EN project: values, bar, two live curves, text input, system info, two background libraries |

## Install

```sh
go get github.com/softovick/dwin-go
# or from this checkout:
go build ./...
```

Requires Go 1.25+. The only external dependencies are `go.bug.st/serial`,
`gopkg.in/yaml.v3`, `golang.org/x/image` (TTF rasterising) and `golang.org/x/sys`.

## Quick start

```go
d := dwin.New(transport)               // *serial.Transport or any dwin.Transport
defer d.Close()
fmt.Println(d.Version())
fmt.Println(d.Resolution())
d.WriteVP(0x5001, []uint16{1234})
d.SetPage(1)
for _, ev := range d.PollEvents(500 * time.Millisecond) {
    fmt.Println(ev)
}
```

Or with a serial port:

```go
t, err := serial.Open("/dev/ttyUSB0", 115200)   // "auto" probing: serial.FindOrFail
```

Compile and flash a project:

```sh
go run ./cmd/dwin build demo/project.yaml out # out/DWIN_SET, out/ui.json, out/lang.json, previews
go run ./cmd/dwin disk  out/DWIN_SET out/firmware.img --size 64
go run ./cmd/dwin push  demo/project.yaml -port COM3
```

`dwin push` freezes the GUI, writes the full `14.bin` first, reboots and waits for the panel,
then shows the notice page, writes the `keep_slots` libraries, redraws the notice and streams
touch/init/fonts/images, updating the on-screen percentage after every 32 KiB block.

## Demo

```sh
go run demo/build.go --image             # firmware + flash image
go run ./cmd/dwin-demo --port COM3       # drive values, language, curves, input
```

`dwin-demo` reads `out/ui.json` and `out/lang.json`, switches the background ICL when a
page changes, and streams values and curves over UART. The demo is self-contained (YAML,
TTF, backgrounds) and uses two background libraries to exercise the 256 KiB slot workaround.

`dwin disk` skips `T5LCFG.CFG` by default: LCD timing and touch bytes are panel-specific. Use `--with-cfg` only when the project patched a vendor `libraries.cfg_base` from this panel.

## Releases

Every tag builds a GitHub Release with the package/executables, `firmware.img.gz` (gunzip before writing) and
`DWIN_SET.zip` for the 480×320 T5L1 demo panel, and a demo bundle. The image carries a CFG
for that panel; replace it with the vendor CFG before using another display.

## Documentation

* [Protocol](docs/en/protocol.md)
* [Binary formats](docs/en/data-formats.md)
* [YAML, fonts, images, updates, charts](docs/en/compiler.md)
* [All widgets and fields](docs/en/widgets.md)
* [UART update order and recovery](docs/en/update.md)
* [Hardware notes](docs/en/hardware.md)
* [Development](docs/en/development.md)
* Русская документация: [docs/ru](docs/ru)

## Tests

```sh
go test ./...
go vet ./...
```

The suite covers CRC/frames, every widget record, generic-vs-typed byte equality, compiler
output, font/image generation, background splitting, FAT32 image structure and the UART
update order/progress.

## License

MIT OR Apache-2.0.
